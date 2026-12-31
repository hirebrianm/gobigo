package analysis

import (
	"errors"
	"go/ast"
	"go/token"
	"go/types"
	"strconv"
	"strings"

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
	// localizedFieldFaults marks the struct type names of brokenTypeNames whose
	// only diagnostic is a field name the source declares twice over. The fault is
	// the field's own — the variable index holds that field object and brokenStructs
	// holds the struct — so every field type the checker recovered stays usable and
	// the name still denotes the struct the source states. Only the shared semantic
	// premise reads this distinction: a name a rule refuses through brokenTypeNames,
	// through a struct's own layout or through the closure stays refused exactly as
	// it was. One map is shared across a package selection.
	localizedFieldFaults map[*types.TypeName]bool
	// brokenTypeNames marks the type objects a checker diagnostic reaches, keyed
	// by the object the checker's own scope resolves for the declared name. A
	// redeclared type spec still leaves go/types holding a usable object for the
	// name, so the recovered type alone cannot show the declaration was sound. One
	// map is shared across a package selection: a proof in one file must see a
	// faulty declaration in another.
	brokenTypeNames map[*types.TypeName]bool
	// brokenConstants marks the constants a checker diagnostic reaches by name or
	// value expression, every constant whose value reads one, and every constant
	// whose declaration — an explicit type, a conversion or a nested type
	// expression — reads a type the broken-name index reaches. A duplicate package
	// declaration still leaves go/types holding a usable object and value for the
	// name, so the recovered value alone cannot show the count is sound. One map
	// is shared across a package selection: a caller in one file must see a faulty
	// declaration in another, a derived constant must inherit its base's fault, and
	// an erroneous check leaves the map in place, empty when no constant is faulty,
	// so the broken-name closure extends the one map every copy of the selection
	// holds. The readers of a count and the leaves that read one consult it.
	brokenConstants map[*types.Const]bool
	// brokenVariables marks the variables a checker hard diagnostic reaches at a
	// declared name's own site — a name the source declares twice, a package
	// variable or a struct field alike — and every inferred variable declaration
	// whose matched initializer reads one. A duplicate declaration still leaves
	// go/types holding a usable object for it, so the recovered type alone cannot
	// show the declaration named one storage: the diagnostic at the name site
	// does. One map is shared across a package selection: a reader in one file
	// must see a faulty declaration in another, and an erroneous check leaves the
	// map in place, empty when no variable is faulty, so the broken-name closure
	// extends the one map every copy of the selection holds. Reads of a variable,
	// stores into one, field reads through a selection and the variable-return
	// proof consult it.
	brokenVariables map[*types.Var]bool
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

// indexBrokenTypes marks every type spec the checker reported a problem inside,
// the ones a function body states included: the closure downstream walks local
// declarations, so a rejected local alias has to be seeded exactly like a
// top-level one. The name the checker's own scope resolves for that spec goes
// into brokenTypeNames, and the underlying struct of a struct spec goes into
// brokenStructs. Neither recovered type nor recovered field shows the spec was
// sound. A redeclared spec has no definition of its own, so the surviving
// declaration carries the mark the readers of that name consult. Parentheses
// around the type are transparent, and an unlocated diagnostic marks every type
// spec. A struct whose diagnostics land only on its declared field names is
// marked in localizedFieldFaults as well, which is the one distinction the shared
// premise reads (see fieldNameFaultsOnly).
func indexBrokenTypes(fset *token.FileSet, parsed *ast.File, ev evidence, index problemIndex) {
	if !index.invalid && len(index.offsets) == 0 {
		return
	}
	ast.Inspect(parsed, func(node ast.Node) bool {
		general, ok := node.(*ast.GenDecl)
		if !ok || general.Tok != token.TYPE {
			return true
		}
		for _, spec := range general.Specs {
			typeSpec, ok := spec.(*ast.TypeSpec)
			if !ok || (!index.invalid && !specHoldsProblem(fset, typeSpec, index)) {
				continue
			}
			typeName, ok := ev.defs[typeSpec.Name].(*types.TypeName)
			if !ok {
				continue
			}
			ev.brokenTypeNames[typeName] = true
			if _, isStruct := ast.Unparen(typeSpec.Type).(*ast.StructType); !isStruct {
				continue
			}
			if fieldNameFaultsOnly(fset, typeSpec, index) {
				ev.localizedFieldFaults[typeName] = true
			}
			// The underlying struct is what the copy, field, storage and selector
			// checks read.
			if structure, ok := underlyingOf(typeName.Type()).(*types.Struct); ok {
				ev.brokenStructs[structure] = true
			}
		}
		return true
	})
}

// fieldNameFaultsOnly reports whether every diagnostic inside one struct type
// spec's own physical range lands on a field name the spec declares. The name the
// source declares a field twice over is refused at the field object the checker
// resolved, so the defect is the field's own and the name still denotes the struct
// the source states: the shared premise does not extend it to a declaration that
// reads only a sound field. A diagnostic anywhere else in the spec — a field type
// the checker could not resolve, a malformed tag, the type name declared twice
// over — leaves the name itself rejected, because nothing there shows the
// declaration the name states was sound. An unlocated diagnostic places no fault
// and refuses the distinction.
func fieldNameFaultsOnly(fset *token.FileSet, spec *ast.TypeSpec, index problemIndex) bool {
	structure, ok := ast.Unparen(spec.Type).(*ast.StructType)
	if !ok || structure.Fields == nil || index.invalid {
		return false
	}
	start, end := physical(fset, spec.Pos()), physical(fset, spec.End())
	if !start.Valid() || !end.Valid() {
		return false
	}
	offsets := index.offsetsIn(start.Offset, end.Offset)
	if len(offsets) == 0 {
		return false
	}
	// The spec declares its field names in source order, so the two sorted lists
	// settle in one pass. Several diagnostics may land on one name, anything before
	// the first name of a field — the struct keyword, an embedded field, a field
	// type, a tag — refuses, and a diagnostic left past the last name refuses too.
	at := 0
	for _, field := range structure.Fields.List {
		for _, name := range field.Names {
			span, stop := physical(fset, name.Pos()), physical(fset, name.End())
			if !span.Valid() || !stop.Valid() {
				return false
			}
			if at >= len(offsets) || offsets[at] >= stop.Offset {
				continue
			}
			if offsets[at] < span.Offset {
				return false
			}
			for at < len(offsets) && offsets[at] < stop.Offset {
				at++
			}
		}
	}
	return at == len(offsets)
}

// propagateBrokenDependencies closes the broken indexes over the declarations that
// read a faulty one, in either direction. go/types holds a usable object for
// `type Count Base` even when the checker rejects Base itself, for a constant
// whose declaration reads a rejected name, and for a variable whose matched
// initializer reads one, so a recovered type, count or storage alone does not
// show a derived declaration was sound: whatever a faulty declaration reaches
// through the names the source reads is faulty as well. A constant states its count
// over whatever its declaration names — an explicit type, a conversion, a nested
// type expression — and a type declares itself over whatever its right-hand side
// names — an array length or a type argument included — so the closure carries both
// kinds of object on one graph and a chain that alternates between them settles the
// same way. An inferred variable declaration states its width over the one value
// its name maps to, by position, and the closure carries those objects on the
// same graph.
//
// The walk reaches every type, constant and variable declaration of the selection,
// including the ones a function body states, and builds the reverse edges from
// the checker's own objects for every name a declaration reads, whatever that
// shape is and with parentheses and aliases included, so no spelling, underlying
// type or struct identity takes part. Outputs group by the declaration
// expression: an edge names the expression a spec reads through rather than each
// object the spec declares over it, so an expression that reads R objects and
// declares M of them costs R + M edges instead of R × M, an implicit repetition
// walks its inherited expression once, and the drain spends each expression
// once. A worklist seeded by every directly marked object visits each object
// once, so a chain settles without recursion and a cyclic declaration cannot
// loop. A struct is never marked broken because a name derived from it is
// faulty, so a sound getter over a struct a broken chain reads keeps its proof.
//
// The constant and variable indexes are extended in place. An erroneous check
// leaves the maps in place, empty when no constant or variable is faulty, so every
// copy the selection holds shares them and sees what the closure adds; a clean
// check leaves the indexes empty and the closure builds no graph.
//
// The caller must run this once every direct mark of the selection exists,
// because the closure is only as wide as the marks it is seeded with, and before
// any leaf, method or scan helper is indexed, because those proofs read the
// closed indexes.
func propagateBrokenDependencies(ev evidence, files []*ast.File) {
	if len(ev.brokenTypeNames) == 0 && len(ev.brokenConstants) == 0 && len(ev.brokenVariables) == 0 {
		return
	}
	// outputs holds each distinct declaration expression once, with every object
	// the declaration maps to it. affected is the reverse graph, from an object an
	// expression reads to the expressions that read it.
	outputs := map[ast.Expr][]types.Object{}
	affected := map[types.Object][]ast.Expr{}
	// link records one object a declaration states over one expression. The
	// first link walks the expression's reads; later links only add to the
	// outputs an implicit repetition or a shared value lists.
	link := func(expr ast.Expr, object types.Object, typeExpr bool) {
		outputs[expr] = append(outputs[expr], object)
		if len(outputs[expr]) > 1 {
			return
		}
		var reads []types.Object
		if typeExpr {
			reads = typeObjectsRead(ev, expr)
		} else {
			reads = valueObjectsRead(ev, expr)
		}
		for _, read := range reads {
			affected[read] = append(affected[read], expr)
		}
	}
	for _, parsed := range files {
		ast.Inspect(parsed, func(node ast.Node) bool {
			general, ok := node.(*ast.GenDecl)
			if !ok {
				return true
			}
			switch general.Tok {
			case token.TYPE:
				for _, spec := range general.Specs {
					typeSpec, ok := spec.(*ast.TypeSpec)
					if !ok {
						continue
					}
					declared, ok := ev.defs[typeSpec.Name].(*types.TypeName)
					if !ok {
						continue
					}
					link(typeSpec.Type, declared, true)
				}
			case token.CONST:
				// A spec that states no value repeats the value list, and the type
				// that travels with it, of the nearest earlier spec in the same
				// block that stated them, and inherits their dependencies the same
				// way. A spec that states values states its own types, written or
				// inferred, so the type it carries is the one the repetitions below
				// inherit.
				var inheritedType ast.Expr
				var inheritedValues []ast.Expr
				for _, spec := range general.Specs {
					value, ok := spec.(*ast.ValueSpec)
					if !ok {
						continue
					}
					declaredType := value.Type
					values := value.Values
					if len(values) > 0 {
						inheritedValues = values
						inheritedType = declaredType
					} else {
						values = inheritedValues
						if declaredType == nil {
							declaredType = inheritedType
						}
					}
					for i, name := range value.Names {
						konst, ok := ev.defs[name].(*types.Const)
						if !ok {
							// The checker declined to declare this name, so nothing
							// a reader could resolve denotes it here.
							continue
						}
						if declaredType != nil {
							link(declaredType, konst, true)
						}
						// A value list the names cannot map states no count for any
						// name it declares, and the diagnostic pass already refuses
						// them all, so the ordinal pairing ends where the values do.
						if i < len(values) {
							link(values[i], konst, false)
						}
					}
				}
			case token.VAR:
				// An inferred spec takes each name's width from the one value it
				// maps to, by position, so each name reads what its own value
				// reads. The one-value form that feeds several names — a
				// multi-result call — feeds every name the same dependency, so
				// none pairs to the first name alone. A spec that states its type
				// states the width itself, independent of any value, so it links
				// no dependency, and a list the names cannot map links no name.
				for _, spec := range general.Specs {
					value, ok := spec.(*ast.ValueSpec)
					if !ok || value.Type != nil || len(value.Values) == 0 {
						continue
					}
					for i, name := range value.Names {
						variable, ok := ev.defs[name].(*types.Var)
						if !ok {
							continue
						}
						if len(value.Values) == len(value.Names) {
							link(value.Values[i], variable, false)
						} else if len(value.Values) == 1 {
							link(value.Values[0], variable, false)
						}
					}
				}
			}
			return true
		})
	}
	var queue []types.Object
	for name := range ev.brokenTypeNames {
		queue = append(queue, name)
	}
	for konst := range ev.brokenConstants {
		queue = append(queue, konst)
	}
	for variable := range ev.brokenVariables {
		queue = append(queue, variable)
	}
	for len(queue) > 0 {
		object := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		for _, expr := range affected[object] {
			declared, ok := outputs[expr]
			if !ok {
				continue
			}
			// An expression spent by one trigger is deleted, which leaves every
			// later read of it a no-op.
			delete(outputs, expr)
			for _, dependent := range declared {
				switch dependent := dependent.(type) {
				case *types.TypeName:
					if ev.brokenTypeNames[dependent] {
						continue
					}
					ev.brokenTypeNames[dependent] = true
					queue = append(queue, dependent)
				case *types.Const:
					if ev.brokenConstants[dependent] {
						continue
					}
					ev.brokenConstants[dependent] = true
					queue = append(queue, dependent)
				case *types.Var:
					if ev.brokenVariables[dependent] {
						continue
					}
					ev.brokenVariables[dependent] = true
					queue = append(queue, dependent)
				}
			}
		}
	}
}

// typeObjectsRead lists the objects a type expression reads, by the object the
// checker's own uses resolve each of them to: the type names and the constants an
// array length or a type argument can name. Every shape is walked, because the
// right-hand side derives the declaration from whatever it names and the root shape
// carries no evidence of that: a slice, a map, a function or a pointer over a name
// reads the names it spells just as a bare name does, and the inspection reaches a
// nested type argument, so `Pair[[]Broken, int]` reads Broken as well as Pair, and
// `[Count]int` reads Count as well.
//
// A struct body is the one exception. The names a field mentions are not a
// declaration the struct derives from, so the inspection stops at a struct: a field
// naming a faulty type does not on its own mark that struct broken, though a problem
// the checker reports inside the struct spec still does.
func typeObjectsRead(ev evidence, expr ast.Expr) []types.Object {
	var objects []types.Object
	ast.Inspect(expr, func(node ast.Node) bool {
		if _, isStruct := node.(*ast.StructType); isStruct {
			return false
		}
		ident, ok := node.(*ast.Ident)
		if !ok {
			return true
		}
		switch object := ev.uses[ident].(type) {
		case *types.TypeName:
			objects = append(objects, object)
		case *types.Const:
			objects = append(objects, object)
		}
		return true
	})
	return objects
}

// valueObjectsRead lists the objects a value expression reads, by the object the
// checker's own uses resolve each of them to: a constant derived from another or a
// variable whose matched initializer reads another reads it, and a conversion or a
// nested type expression reads the type names it spells. A function literal body is
// a scope of its own that the declaration walk indexes separately, and the value it
// computes is not part of this expression's count, so its reads are no dependency
// of it.
func valueObjectsRead(ev evidence, expr ast.Expr) []types.Object {
	var objects []types.Object
	ast.Inspect(expr, func(node ast.Node) bool {
		if _, isFuncLit := node.(*ast.FuncLit); isFuncLit {
			return false
		}
		ident, ok := node.(*ast.Ident)
		if !ok {
			return true
		}
		switch object := ev.uses[ident].(type) {
		case *types.TypeName:
			objects = append(objects, object)
		case *types.Const:
			objects = append(objects, object)
		case *types.Var:
			objects = append(objects, object)
		}
		return true
	})
	return objects
}

// specHoldsProblem reports whether the checker reported a problem inside the
// spec's own physical range.
func specHoldsProblem(fset *token.FileSet, spec *ast.TypeSpec, index problemIndex) bool {
	start := physical(fset, spec.Pos())
	end := physical(fset, spec.End())
	return start.Valid() && end.Valid() && index.contains(start.Offset, end.Offset)
}

// newEvidence creates the maps one go/types run fills, plus the broken-declaration
// indexes the diagnostic pass fills. A caller that checks a selection of files
// together shares one set of them across the whole batch, because each is keyed
// by the syntax node or the checked type it records and no node belongs to two
// trees.
func newEvidence() evidence {
	return evidence{
		types:                map[ast.Expr]types.TypeAndValue{},
		defs:                 map[*ast.Ident]types.Object{},
		uses:                 map[*ast.Ident]types.Object{},
		selections:           map[*ast.SelectorExpr]*types.Selection{},
		brokenStructs:        map[*types.Struct]bool{},
		brokenTypeNames:      map[*types.TypeName]bool{},
		localizedFieldFaults: map[*types.TypeName]bool{},
		// brokenConstants stays nil until an erroneous check fills it, so a
		// clean check allocates nothing for it.
	}
}

// typeCheck runs one go/types check over the given trees against the file set,
// delivering its diagnostics through report except for the false
// unused-variable reports the map-literal rule below accounts for.
//
// A nil importer is deliberate: it loads nothing, so an import is always
// unresolved and nothing is read from a build list, a cache, or a network. An
// unresolved import binds the import name to a placeholder package with an empty
// scope, so a map literal keyed by one of its exported members cannot resolve
// its key; the checker then skips the literal's value and reports the string
// variable held there unused even though the source uses it. Diagnostics are
// therefore collected during the check and replayed through report afterwards,
// dropping only those false reports. The aggregate error Check returns is
// discarded because the collected diagnostics already hold every report, and the
// package result is not needed: the rules read individual expression types, not
// the package as a whole.
//
// A check that reported anything also fills the evidence's broken-constant and
// broken-variable indexes, from the same diagnostics and the same checked
// objects, before the replay, and leaves the indexes in place — empty when no
// constant or variable is faulty — so the broken-name closure can extend the one
// map the selection shares. A clean check reports nothing and leaves both indexes
// nil, so nothing is walked and nothing is allocated for them.
func typeCheck(fset *token.FileSet, ev *evidence, pkg string, files []*ast.File, report func(error)) {
	info := &types.Info{
		Types:      ev.types,
		Defs:       ev.defs,
		Uses:       ev.uses,
		Scopes:     map[ast.Node]*types.Scope{},
		Selections: ev.selections,
	}
	var diagnostics []error
	conf := types.Config{Importer: nil, Error: func(err error) { diagnostics = append(diagnostics, err) }}
	_, _ = conf.Check(pkg, fset, files, info)
	if len(diagnostics) > 0 {
		indexBrokenConstants(ev, files, diagnostics)
		indexBrokenVariables(ev, diagnostics)
	}
	replayDiagnostics(info, files, diagnostics, report)
}

// unusedVariableDiagnostic is the exact shape of the checker's soft
// unused-variable report, the only kind of diagnostic this analysis may
// suppress. The prose never leaves the matching logic; it is what identifies
// the report.
const unusedVariableDiagnostic = "declared and not used: "

// replayDiagnostics delivers the collected checker diagnostics to report in the
// order the checker produced them. A diagnostic may be dropped only when it is
// the soft unused-variable report for a declaration the map-literal rule below
// accounts for; more than one local can qualify. Every other diagnostic passes
// through, including any other unused-variable report.
func replayDiagnostics(info *types.Info, files []*ast.File, diagnostics []error, report func(error)) {
	var eligible map[token.Pos]string
	if hasUnusedCandidate(diagnostics) {
		eligible = eligibleUnusedDeclarations(info, files)
	}
	for _, err := range diagnostics {
		var checkerErr types.Error
		if eligible != nil && errors.As(err, &checkerErr) && checkerErr.Soft {
			if name, ok := eligible[checkerErr.Pos]; ok && checkerErr.Msg == unusedVariableDiagnostic+name {
				continue
			}
		}
		report(err)
	}
}

// hasUnusedCandidate reports whether any collected diagnostic is a soft
// unused-variable report the map-literal rule can account for, so the trees are
// walked only when such a diagnostic exists.
func hasUnusedCandidate(diagnostics []error) bool {
	for _, err := range diagnostics {
		var checkerErr types.Error
		if errors.As(err, &checkerErr) && checkerErr.Soft && strings.HasPrefix(checkerErr.Msg, unusedVariableDiagnostic) {
			return true
		}
	}
	return false
}

// eligibleUnusedDeclarations maps the position of each variable declaration the
// checker can wrongly report unused to the variable's name, for the one shape
// this analysis recognizes.
//
// A declaration enters the map only when every fact holds: the literal's checked
// type is exactly map[string]string, the key is a direct exported selector on a
// package name the checker bound in this file, the value is a bare identifier
// the checker recorded no use for, and the checker's scopes resolve that
// identifier, at its own position, to a builtin string variable. A missing fact
// keeps the diagnostic.
func eligibleUnusedDeclarations(info *types.Info, files []*ast.File) map[token.Pos]string {
	eligible := map[token.Pos]string{}
	for _, file := range files {
		ast.Inspect(file, func(node ast.Node) bool {
			literal, ok := node.(*ast.CompositeLit)
			if !ok {
				return true
			}
			mapType, ok := info.Types[literal].Type.(*types.Map)
			if !ok ||
				!types.Identical(mapType.Key(), types.Typ[types.String]) ||
				!types.Identical(mapType.Elem(), types.Typ[types.String]) {
				return true
			}
			for _, elt := range literal.Elts {
				entry, ok := elt.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				value, ok := entry.Value.(*ast.Ident)
				if !ok || info.Uses[value] != nil || !exportedImportMember(info, entry.Key) {
					continue
				}
				if variable := resolvedStringVar(info, file, value); variable != nil {
					eligible[variable.Pos()] = variable.Name()
				}
			}
			return true
		})
	}
	return eligible
}

// exportedImportMember reports whether key is a direct selector whose subject
// the checker bound in this file as a package name and whose member is
// exported.
func exportedImportMember(info *types.Info, key ast.Expr) bool {
	selector, ok := key.(*ast.SelectorExpr)
	if !ok || !selector.Sel.IsExported() {
		return false
	}
	subject, ok := selector.X.(*ast.Ident)
	if !ok {
		return false
	}
	_, ok = info.Uses[subject].(*types.PkgName)
	return ok
}

// resolvedStringVar returns the variable the value identifier denotes when the
// checker's own scopes resolve it, at the identifier's position, to a builtin
// string variable, and nil when any fact is missing. The lookup is bounded by
// the identifier's position, so a shadowed inner use resolves to the innermost
// declaration and never marks an outer declaration eligible.
func resolvedStringVar(info *types.Info, file *ast.File, value *ast.Ident) *types.Var {
	fileScope := info.Scopes[file]
	if fileScope == nil {
		return nil
	}
	scope := fileScope.Innermost(value.Pos())
	if scope == nil {
		return nil
	}
	_, object := scope.LookupParent(value.Name, value.Pos())
	variable, ok := object.(*types.Var)
	if !ok || !types.Identical(variable.Type(), types.Typ[types.String]) {
		return nil
	}
	return variable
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

// valueEstablished reports whether the checker recorded one expression as a value
// of an established type.
//
// A type name written where a value belongs is not one: the checker still records
// the type the name denotes, so the recovered type alone does not say the source
// evaluated to it. Reading such a record as an operand would claim a value the
// program never has.
func (ev *evidence) valueEstablished(expr ast.Expr) bool {
	recorded, ok := ev.types[expr]
	return ok && recorded.Type != nil && recorded.IsValue()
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
