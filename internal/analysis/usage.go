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
//
// A shadow is a package-level declaration that hides a predeclared type,
// constant, function or the zero value nil, which the whole package then reads
// as its own declaration.
type FileUsage struct {
	Package      string
	Shadows      []ShadowedType
	Declarations []DeclarationUsage
}

// ShadowedType locates a package-level declaration that hides a predeclared
// name.
type ShadowedType struct {
	Name string
	Line int
}

// DeclarationUsage lists the predeclared names reached directly or through
// same-file declarations: types, constants, functions and the zero value nil.
// Names are unique and sorted.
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
			if node.Recv == nil {
				u.noteShadow(a, node.Name.Name, node)
			}
		case *ast.GenDecl:
			u.indexSpecs(a, node)
		}
	}
}

// A declaration of a predeclared name replaces the universe's object with the
// package's own for the whole package, however the declaration is spelled.
func (u *propagation) noteShadow(a *analyzer, name string, node ast.Node) {
	if Predeclared(name) == NotPredeclared {
		return
	}
	u.shadows = append(u.shadows, ShadowedType{
		Name: name,
		Line: physicalLine(a, node),
	})
}

// In a const group an omitted expression list repeats the last explicit
// one, including its type. Each var spec always stands on its own.
func (u *propagation) indexSpecs(a *analyzer, decl *ast.GenDecl) {
	var explicit *ast.ValueSpec
	for _, spec := range decl.Specs {
		switch spec := spec.(type) {
		case *ast.TypeSpec:
			u.owner(spec, a.evidence.defs[spec.Name])
			u.noteShadow(a, spec.Name.Name, spec)
		case *ast.ValueSpec:
			owner := spec
			if decl.Tok == token.CONST && len(spec.Values) == 0 && explicit != nil {
				owner = explicit
			} else {
				explicit = spec
			}
			for _, name := range spec.Names {
				u.owner(owner, a.evidence.defs[name])
				u.noteShadow(a, name.Name, spec)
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
// as any predeclared name.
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
	object = declaredObject(object)
	if name := universeName(object); name != "" {
		direct.universe = append(direct.universe, name)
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

// A method selected through an instantiated generic type, a bound method value
// or a method expression resolves to an instantiated method object, which no
// declaration indexes. Origin returns the declaration the method came from, by
// identity and never by spelling, so each of those routes still names its own
// owner and an unrelated method keeps its own.
func declaredObject(object types.Object) types.Object {
	if method, ok := object.(*types.Func); ok {
		return method.Origin()
	}
	return object
}

// universeName returns name when object is the universe block's own object of
// that name, so a local, parameter, member or field of the same spelling cannot
// masquerade as a predeclared name. Every kind of universe object can be hidden,
// the zero value nil included, so one lookup of the resolved object's name
// answers the reference instead of classifying the spelling.
func universeName(object types.Object) string {
	name := object.Name()
	if types.Universe.Lookup(name) != object {
		return ""
	}
	return name
}

// PredeclaredKind names the category of a predeclared identifier, following the
// grouping the Go specification uses for them.
type PredeclaredKind int

const (
	// NotPredeclared is the kind of every name the universe block does not declare.
	NotPredeclared PredeclaredKind = iota
	// PredeclaredType is a universe type such as int, string or error.
	PredeclaredType
	// PredeclaredBoolean is one of the two universe Boolean constants true and false.
	PredeclaredBoolean
	// PredeclaredConstant is the remaining universe constant, iota.
	PredeclaredConstant
	// PredeclaredNil is the universe's zero value, which the Go specification
	// lists apart from its types, constants and functions.
	PredeclaredNil
	// PredeclaredFunction is a universe function such as len, cap or make.
	PredeclaredFunction
)

// Predeclared reports the kind of the universe object named name. It matches the
// universe's own declaration of the name, not the spelling of a local one. A
// package-level declaration reads its kind to decide whether it hides anything
// and diagnostics read it to name what is hidden; a reference is matched by
// object identity instead.
func Predeclared(name string) PredeclaredKind {
	switch object := types.Universe.Lookup(name).(type) {
	case *types.TypeName:
		return PredeclaredType
	case *types.Const:
		if object.Name() == "true" || object.Name() == "false" {
			return PredeclaredBoolean
		}
		return PredeclaredConstant
	case *types.Nil:
		return PredeclaredNil
	case *types.Builtin:
		return PredeclaredFunction
	}
	return NotPredeclared
}
