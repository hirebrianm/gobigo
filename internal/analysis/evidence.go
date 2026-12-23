package analysis

import (
	"errors"
	"go/ast"
	"go/token"
	"go/types"
	"strconv"

	"github.com/hirebrianm/gobigo/internal/syntax"
)

// A checker pass resolves the identifiers and types in the selected trees.
// Each file keeps its own diagnostics and imports.
type evidence struct {
	// types maps every expression to its checked type.
	types map[ast.Expr]types.TypeAndValue
	// defs and uses map identifiers to the objects they denote.
	defs map[*ast.Ident]types.Object
	uses map[*ast.Ident]types.Object
	// selections records selector resolution, so a method call can be told apart
	// from a package-qualified call.
	selections map[*ast.SelectorExpr]*types.Selection
	// unresolvedImports lists the import paths the file imports, none of which is
	// loaded by this analysis.
	unresolvedImports []string
	// problems are the file's own type errors, with the position each names.
	problems []problem
	// illTyped reports that the file is syntactically valid but not well typed,
	// apart from anything an unloaded import could explain.
	illTyped bool
	// brokenStructs marks the underlying structs the checker reported a problem
	// inside. A malformed struct spec can still yield recovered fields, so the
	// recovered field types alone cannot show the spec was sound. One map is
	// shared across a package selection: a method file must see the spec
	// diagnostics of the file that declares its receiver type.
	brokenStructs map[*types.Struct]bool
}

// problem is one type error the checker reported, with the physical position it
// names and a short statement of what it means for the analysis.
type problem struct {
	// Position is the physical location the error names, invalid when the
	// checker reported none.
	Position syntax.Position
	// Message states the consequence for the analysis, never the checker's own
	// prose.
	Message string
}

// collectEvidence type-checks the file's own syntax tree against the file set
// built from that tree's existing token positions.
//
// No importer is installed, so no dependency is loaded and no import of the file
// — not even a standard one — is resolved. Every import is therefore outside this
// isolated analysis and is recorded as a limitation. The checker reports each
// unloaded import at its own import specification; that diagnostic is the
// limitation and nothing more, so a valid file that merely imports something is
// never called ill typed for missing context. Errors are collected rather than
// printed, so a file with type problems still yields evidence for the parts that
// resolved.
func collectEvidence(parsed *ast.File, fset *token.FileSet) evidence {
	ev := newEvidence()
	imports := importRanges(parsed, fset)
	typeCheck(fset, &ev, parsed.Name.Name, []*ast.File{parsed}, func(err error) {
		found := summarizeTypeError(fset, err)
		if found.Position.Valid() && inRanges(imports, found.Position.Offset) {
			// The checker could not load the import. That is the limitation
			// collectImports records, not a defect in the file.
			return
		}
		ev.illTyped = true
		ev.problems = append(ev.problems, found)
	})
	ev.collectImports(parsed, fset)
	return ev
}

// indexBrokenStructs marks the underlying struct of every top-level type spec the
// checker reported a problem inside, keyed by the checked struct's identity.
// Recovered fields alone cannot show a malformed spec was sound; an unlocated
// diagnostic marks every top-level struct spec. Parentheses around the struct
// are transparent.
func indexBrokenStructs(fset *token.FileSet, parsed *ast.File, ev evidence, index problemIndex) {
	if !index.invalid && len(index.offsets) == 0 {
		return
	}
	for _, declaration := range parsed.Decls {
		general, ok := declaration.(*ast.GenDecl)
		if !ok || general.Tok != token.TYPE {
			continue
		}
		for _, spec := range general.Specs {
			typeSpec, ok := spec.(*ast.TypeSpec)
			if !ok {
				continue
			}
			if _, isStruct := ast.Unparen(typeSpec.Type).(*ast.StructType); !isStruct {
				continue
			}
			if !index.invalid && !specHoldsProblem(fset, typeSpec, index) {
				continue
			}
			typeName, ok := ev.defs[typeSpec.Name].(*types.TypeName)
			if !ok {
				continue
			}
			if structure, ok := underlyingOf(typeName.Type()).(*types.Struct); ok {
				ev.brokenStructs[structure] = true
			}
		}
	}
}

// specHoldsProblem reports whether the checker reported a problem inside the
// spec's own physical range.
func specHoldsProblem(fset *token.FileSet, spec *ast.TypeSpec, index problemIndex) bool {
	start := physical(fset, spec.Pos())
	end := physical(fset, spec.End())
	return start.Valid() && end.Valid() && index.contains(start.Offset, end.Offset)
}

// newEvidence creates the maps one go/types run fills, plus the broken-struct
// index the diagnostic pass fills. A caller that checks a selection of files
// together shares one set of them across the whole batch, because each is keyed
// by the syntax node or the checked type it records and no node belongs to two
// trees.
func newEvidence() evidence {
	return evidence{
		types:         map[ast.Expr]types.TypeAndValue{},
		defs:          map[*ast.Ident]types.Object{},
		uses:          map[*ast.Ident]types.Object{},
		selections:    map[*ast.SelectorExpr]*types.Selection{},
		brokenStructs: map[*types.Struct]bool{},
	}
}

// typeCheck runs one go/types check over the given trees against the file set,
// reporting every diagnostic through report.
//
// A nil importer is deliberate: it loads nothing, so an import is always
// unresolved and nothing is read from a build list, a cache, or a network. The
// aggregate error Check returns is discarded because the callback already holds
// every diagnostic, and the package result is not needed: the rules read
// individual expression types, not the package as a whole.
func typeCheck(fset *token.FileSet, ev *evidence, pkg string, files []*ast.File, report func(error)) {
	info := &types.Info{
		Types:      ev.types,
		Defs:       ev.defs,
		Uses:       ev.uses,
		Scopes:     map[ast.Node]*types.Scope{},
		Selections: ev.selections,
	}
	conf := types.Config{Importer: nil, Error: report}
	_, _ = conf.Check(pkg, fset, files, info)
}

// importRanges returns the byte ranges the file's import specifications occupy,
// which is how a diagnostic about an unloaded import is told apart from a type
// error in the file's own code.
func importRanges(parsed *ast.File, fset *token.FileSet) []syntax.Range {
	ranges := make([]syntax.Range, 0, len(parsed.Imports))
	for _, spec := range parsed.Imports {
		ranges = append(ranges, syntax.Range{
			Start: physical(fset, spec.Pos()),
			End:   physical(fset, spec.End()),
		})
	}
	return ranges
}

// inRanges reports whether an offset falls inside any of the ranges.
func inRanges(ranges []syntax.Range, offset int) bool {
	for _, r := range ranges {
		if r.Start.Valid() && r.End.Valid() && offset >= r.Start.Offset && offset < r.End.Offset {
			return true
		}
	}
	return false
}

// physical resolves a token position to the physical position it denotes,
// ignoring //line directives.
func physical(fset *token.FileSet, pos token.Pos) syntax.Position {
	resolved := fset.PositionFor(pos, false)
	if !resolved.IsValid() {
		return syntax.Position{}
	}
	return syntax.Position{Offset: resolved.Offset, Line: resolved.Line, Column: resolved.Column}
}

// collectImports records every import the file has. None is loaded: this analysis
// installs no importer, so an import is always outside the isolated evidence, and
// the operations that depend on it are unknown unless a rule models one by name.
//
// The explicit aliases the file declares are checked as they are collected. A name
// declared twice redeclares that identifier, so every repetition after the first
// is one problem at its own physical position and a type-checking gap for the
// file, even when both occurrences name the same path.
//
// This check reads declared identifiers only, so the blank name, the dot name and
// every implicit name are skipped. An implicit import does bind a name in Go, but
// that name cannot be recovered from the path reliably here.
func (ev *evidence) collectImports(parsed *ast.File, fset *token.FileSet) {
	aliases := map[string]bool{}
	for _, spec := range parsed.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			// The parser always produces a well-formed literal, so this cannot
			// happen; the literal itself is the honest fallback.
			path = spec.Path.Value
		}
		ev.unresolvedImports = append(ev.unresolvedImports, path)
		if spec.Name == nil || spec.Name.Name == "_" || spec.Name.Name == "." {
			continue
		}
		if aliases[spec.Name.Name] {
			mark(ev, physical(fset, spec.Name.Pos()))
			continue
		}
		aliases[spec.Name.Name] = true
	}
}

// typeOf returns the checked type of an expression, or nil when none was
// established.
func (ev *evidence) typeOf(expr ast.Expr) types.Type {
	if expr == nil {
		return nil
	}
	return ev.types[expr].Type
}

// resolved reports whether the checker established a type for an expression.
func (ev *evidence) resolved(expr ast.Expr) bool {
	return expr != nil && ev.types[expr].Type != nil
}

// object returns the object an identifier denotes, preferring its definition.
func (ev *evidence) object(ident *ast.Ident) types.Object {
	if object := ev.defs[ident]; object != nil {
		return object
	}
	return ev.uses[ident]
}

// isBuiltin reports whether an identifier denotes the language's own built-in
// of that name.
//
// The assertion is what discovery cannot give: a *types.Builtin is the
// predeclared function, so a declaration or parameter that shadows the name
// resolves to something else and fails this test. A caller must still treat a
// built-in claim as conditional: a shadowing declaration in a sibling file is
// invisible here, so every built-in claim stays conditional (see
// lenShadowAssumption).
func (ev *evidence) isBuiltin(ident *ast.Ident) bool {
	object := ev.object(ident)
	_, ok := object.(*types.Builtin)
	return ok
}

// A type and a function can have the same spelling in different scopes.
func (ev *evidence) isConversion(ident *ast.Ident) bool {
	_, ok := ev.object(ident).(*types.TypeName)
	return ok
}

// isResolvedSelector reports whether a selector's object was established.
//
// A package whose import could not be resolved leaves the selection without an
// object, which is how a call through an unresolved import is told apart from a
// method call on a local type.
func (ev *evidence) isResolvedSelector(selector *ast.SelectorExpr) bool {
	selection := ev.selections[selector]
	return selection != nil && selection.Obj() != nil
}

// typeNameOf returns the type a type expression names, or nil when this file
// cannot resolve it.
//
// Only the shapes a declared type can take are recognized: a plain name, a
// package-qualified name, and a parenthesized version of either. A pointer, a
// slice, a struct, or any other composite is reported by its shape instead, and a
// name this isolated file cannot resolve yields nothing rather than a guess.
func (ev *evidence) typeNameOf(expr ast.Expr) types.Type {
	switch node := expr.(type) {
	case *ast.ParenExpr:
		return ev.typeNameOf(node.X)
	case *ast.Ident:
		if typeName, ok := ev.object(node).(*types.TypeName); ok {
			return typeName.Type()
		}
	case *ast.SelectorExpr:
		if selection := ev.selections[node]; selection != nil {
			if typeName, ok := selection.Obj().(*types.TypeName); ok {
				return typeName.Type()
			}
		}
	}
	return nil
}

// summarizeTypeError records one checker diagnostic as a position and a short
// statement of its consequence.
//
// The checker's prose carries the position and detail this report already has,
// and passing it through as an explanation is exactly what the analysis must not
// do: it would substitute the type checker's debug output for a specific reason.
// The position is kept because it is what makes the statement actionable, and the
// statement is the analyzer's own.
func summarizeTypeError(fset *token.FileSet, err error) problem {
	position := syntax.Position{}
	var checkerErr types.Error
	if errors.As(err, &checkerErr) {
		// The position must be the physical one. The adjusted form would honour a
		// //line directive and report the logical line of a fixture that never had
		// one, which is not where a reader would look.
		position = physical(fset, checkerErr.Pos)
	}
	return newProblem(position)
}

// newProblem states one type problem the checker reported in the analyzer's own
// words, never the checker's prose, with the physical position it names.
func newProblem(position syntax.Position) problem {
	return problem{
		Position: position,
		Message:  "type error reported for this operation; its cost is not classified",
	}
}
