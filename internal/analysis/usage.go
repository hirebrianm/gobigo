package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
	"sort"

	"github.com/hirebrianm/gobigo/internal/syntax"
)

// FileUsage records package-level shadows and predeclared-name dependencies
// without retaining the syntax tree. Declarations uses the same indices as
// Report.Results. Only function and method entries carry dependencies.
type FileUsage struct {
	Package      string
	Shadows      []ShadowedType
	Declarations []DeclarationUsage
}

// ShadowedType locates a package-level declaration that hides a predeclared
// type or Boolean constant name.
type ShadowedType struct {
	Name string
	Line int
}

// DeclarationUsage lists the predeclared types and Boolean constants reached
// directly or through same-file declarations. Names are unique and sorted.
type DeclarationUsage struct {
	Universe []string
}

// AnalyzeWithUsage returns the same report as Analyze and collects type
// dependencies from the same checker pass.
func AnalyzeWithUsage(file syntax.File) (Report, FileUsage, error) {
	var usage FileUsage
	report, err := analyze(file, &usage)
	return report, usage, err
}

func collectUsage(a *analyzer, parsed *ast.File, usage *FileUsage) {
	usage.Package = parsed.Name.Name
	closure := gatherUsage(a, parsed)
	usage.Shadows = closure.shadows
	usage.Declarations = make([]DeclarationUsage, len(a.results))
	for i, result := range a.results {
		if result.Kind != TargetFunction {
			continue
		}
		if decl, ok := result.Target.Node.(*ast.FuncDecl); ok {
			usage.Declarations[i] = DeclarationUsage{Universe: closure.reached[decl]}
		}
	}
}

// Each top-level declaration or spec owns the objects it defines.
// Reverse edges connect each owner to the declarations that use it.
type propagation struct {
	owners     map[types.Object]ast.Node
	order      []ast.Node
	direct     map[ast.Node]*ownerUsage
	dependents map[ast.Node][]ast.Node
	reached    map[ast.Node][]string
	shadows    []ShadowedType
}

type ownerUsage struct {
	universe []string
	depends  map[ast.Node]bool
}

type reach struct {
	owner ast.Node
	name  string
}

// Index all declarations before resolving forward references.
func gatherUsage(a *analyzer, parsed *ast.File) *propagation {
	u := &propagation{
		owners:     map[types.Object]ast.Node{},
		direct:     map[ast.Node]*ownerUsage{},
		dependents: map[ast.Node][]ast.Node{},
	}
	u.indexOwners(a, parsed)
	u.gatherReferences(a)
	u.resolve()
	return u
}

// A shadow must be declared at package scope. A method or field of a predeclared
// name is not a package-level declaration, and a local of that name hides it only
// inside its own scope, so neither hides the name for the other files.
func (u *propagation) indexOwners(a *analyzer, parsed *ast.File) {
	for _, decl := range parsed.Decls {
		switch node := decl.(type) {
		case *ast.FuncDecl:
			u.owner(node, a.evidence.defs[node.Name])
			if node.Recv == nil && PredeclaredBoolean(node.Name.Name) {
				u.shadows = append(u.shadows, ShadowedType{
					Name: node.Name.Name,
					Line: physicalLine(a, node),
				})
			}
		case *ast.GenDecl:
			u.indexSpecs(a, node)
		}
	}
}

// In a const group an omitted expression list repeats the last explicit
// one, including its type. Each var spec always stands on its own.
func (u *propagation) indexSpecs(a *analyzer, decl *ast.GenDecl) {
	var explicit *ast.ValueSpec
	for _, spec := range decl.Specs {
		switch spec := spec.(type) {
		case *ast.TypeSpec:
			u.owner(spec, a.evidence.defs[spec.Name])
			if universeTypeName(spec.Name.Name) != nil || PredeclaredBoolean(spec.Name.Name) {
				u.shadows = append(u.shadows, ShadowedType{
					Name: spec.Name.Name,
					Line: physicalLine(a, spec),
				})
			}
		case *ast.ValueSpec:
			owner := spec
			if decl.Tok == token.CONST && len(spec.Values) == 0 && explicit != nil {
				owner = explicit
			} else {
				explicit = spec
			}
			for _, name := range spec.Names {
				u.owner(owner, a.evidence.defs[name])
				if PredeclaredBoolean(name.Name) {
					u.shadows = append(u.shadows, ShadowedType{
						Name: name.Name,
						Line: physicalLine(a, spec),
					})
				}
			}
		}
	}
}

// Names sharing a value spec also share its type dependencies.
func (u *propagation) owner(node ast.Node, object types.Object) {
	if object == nil {
		return
	}
	if _, seen := u.owners[object]; seen {
		return
	}
	u.owners[object] = node
	if _, indexed := u.direct[node]; indexed {
		return
	}
	u.order = append(u.order, node)
	u.direct[node] = &ownerUsage{depends: map[ast.Node]bool{}}
}

// Use resolved objects so a local, parameter or member name cannot masquerade
// as a predeclared type or Boolean constant.
func (u *propagation) gatherReferences(a *analyzer) {
	for _, owner := range u.order {
		direct := u.direct[owner]
		ast.Inspect(owner, func(node ast.Node) bool {
			switch child := node.(type) {
			case *ast.Ident:
				u.reference(a.evidence.uses[child], direct)
			case *ast.SelectorExpr:
				if selection := a.evidence.selections[child]; selection != nil {
					u.reference(selection.Obj(), direct)
				}
			}
			return true
		})
	}
}

func (u *propagation) reference(object types.Object, direct *ownerUsage) {
	if object == nil {
		return
	}
	if typeName, ok := object.(*types.TypeName); ok && types.Universe.Lookup(typeName.Name()) == typeName {
		direct.universe = append(direct.universe, typeName.Name())
		return
	}
	if universeBoolean(object.Name()) == object {
		direct.universe = append(direct.universe, object.Name())
		return
	}
	if dependency := u.owners[object]; dependency != nil {
		direct.depends[dependency] = true
	}
}

// Visit each declaration and type name pair once, even in a cycle.
// Sorting the final names keeps diagnostics independent of map iteration order.
func (u *propagation) resolve() {
	for _, owner := range u.order {
		for dependency := range u.direct[owner].depends {
			u.dependents[dependency] = append(u.dependents[dependency], owner)
		}
	}
	queued := map[reach]bool{}
	u.reached = map[ast.Node][]string{}
	var pending []reach
	queue := func(owner ast.Node, name string) {
		pair := reach{owner: owner, name: name}
		if queued[pair] {
			return
		}
		queued[pair] = true
		pending = append(pending, pair)
		u.reached[owner] = append(u.reached[owner], name)
	}
	for _, owner := range u.order {
		for _, name := range u.direct[owner].universe {
			queue(owner, name)
		}
	}
	for len(pending) > 0 {
		pair := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		for _, referencer := range u.dependents[pair.owner] {
			queue(referencer, pair.name)
		}
	}
	for _, reached := range u.reached {
		sort.Strings(reached)
	}
}

// Use the physical position, including in files with line directives.
func physicalLine(a *analyzer, node ast.Node) int {
	if found := a.nodes[node]; found != nil && found.Range.Start.Valid() {
		return found.Range.Start.Line
	}
	return 0
}

func universeTypeName(name string) *types.TypeName {
	typeName, ok := types.Universe.Lookup(name).(*types.TypeName)
	if !ok {
		return nil
	}
	return typeName
}

// Only the two predeclared Boolean constants carry the values a Boolean proof
// reads, so a package-level declaration of either hides one. Match the universe's
// own objects rather than the spelling.
func universeBoolean(name string) *types.Const {
	if name != "true" && name != "false" {
		return nil
	}
	constant, ok := types.Universe.Lookup(name).(*types.Const)
	if !ok {
		return nil
	}
	return constant
}

// PredeclaredBoolean reports whether a package-level declaration of name hides
// one of the two predeclared Boolean constants.
func PredeclaredBoolean(name string) bool {
	return universeBoolean(name) != nil
}
