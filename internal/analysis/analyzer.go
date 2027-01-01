package analysis

import (
	"fmt"
	"go/ast"
	"go/types"
	"slices"
	"strings"

	"github.com/hirebrianm/gobigo/internal/syntax"
)

// analyzer holds the state of one Analyze call. It is created by Analyze,
// discarded when Analyze returns, and never stored anywhere reachable later.
type analyzer struct {
	// evidence carries the checker bindings and diagnostics for this file.
	evidence evidence
	// Sorted diagnostic offsets belong to this file alone.
	problems problemIndex
	// nodes maps a syntax node to its discovered *syntax.Node, so a result
	// carries the exact node discovery reported rather than a copy.
	nodes map[ast.Node]*syntax.Node
	// statements memoizes the classification of each statement, so a body is
	// composed once whether it is reached through a declaration or through the
	// traversal. The inner range of a proved pair also holds an entry the outer
	// proof wrote, which is why that range is never classified a second time.
	statements map[ast.Stmt]classification
	// expressions memoizes the classification of each expression, for the same
	// reason.
	expressions map[ast.Expr]classification
	// declarations memoizes the whole-declaration verdict of each function this
	// analyzer's rules classify, so the wrapper chain and the walk over the tree read
	// one verdict per declaration however many rules ask for it.
	declarations map[*ast.FuncDecl]classification
	// scalarLeaves maps each function or method declared with a body to its
	// eligibility for direct calls: free functions by the leaf rule, methods by
	// the value-receiver method leaf rule. Missing keys have no known body.
	// Analyze holds one index of the file it was given; AnalyzePackage shares one
	// index of the whole selection, filled before any traversal begins.
	scalarLeaves map[*types.Func]bool
	// methods records the method declarations of the selection by the one slot each
	// claims: the canonical receiver type the checker holds and the method's own
	// name. A direct method wrapper reads both sides of its hop through this index
	// and never re-proves the callee, which is what keeps the chain one hop. One
	// index is shared by the whole selection and is filled after the broken-name
	// index has closed over it and before any classification, so a wrapper in one
	// file sees the declaration another file holds, whatever the order.
	methods map[methodSlot]methodEntry
	// transforms settles, by checker object, which free functions of the analyzed
	// scope are unsigned word transforms: declarations that rearrange one unsigned
	// integer they hold by value using nothing but operations the rules already cost,
	// whose calls resolve to other such declarations. One chain is shared by the whole
	// selection, and each candidate keeps the analyzer of the file that declares it,
	// so a proof reads its own declaration's syntax and diagnostics whichever file
	// asks for it.
	transforms *wordChain
	// wrappers settles, by checker object, which free functions of the analyzed scope
	// are wrappers a caller may compose: declarations whose straight-line body makes no
	// call but one to a scalar leaf, a scalar value-receiver method leaf, a plain scan
	// helper, another such wrapper or the predeclared len or cap, assigns only to its
	// own locals or to the blank identifier, references no package variable directly and
	// reaches its own end, and whose whole declaration the ordinary rules already bound.
	// The gate reads that shape and no effect of the calls the body holds.
	// One chain is shared by the whole selection, and each candidate keeps the
	// analyzer of the file that declares it, so a proof reads its own declaration's
	// syntax and diagnostics whichever file asks for it. The proof is lazy, so it runs
	// after every helper index is built.
	wrappers *wrapperChain
	// tables settles, by checker object, which free functions of the analyzed scope
	// are constant-table reads: fixed-width scalar helpers whose whole body reads
	// elements of constants the source fixes as string tables and holds no call
	// but the conversions the checker verified. One chain is shared by the whole
	// selection, and each candidate keeps the analyzer of the file that declares
	// it, so a proof reads its own declaration's syntax and diagnostics whichever
	// file asks for it. The proof is lazy, so it runs after the broken-name index
	// has closed over the selection.
	tables *tableChain
	// scanHelpers maps the functions declared with a body whose complete scalar slice
	// traversals the rules proved to what was proved about them. It is kept separate
	// from scalar leaf eligibility. It is prepared after the scalar leaves and before
	// any file is classified, and AnalyzePackage shares one index of the whole
	// selection across its prepared analyzers. A forwarded scan resolves the callee by
	// this object identity, reads the parameter it ranges over from the callee's own
	// signature, and reads the entry here. A missing key has no proved traversal.
	scanHelpers map[*types.Func]scanHelper
	// rewritten memoizes, per declaration of this file, the set of that declaration's
	// own parameters its body stores into or takes the address of. The straight-line
	// composition states a scan helper's bound in the length a parameter held at
	// function entry, and that is the length the call sees only while nothing rewrote
	// that descriptor, so the walk runs once per declaration however many calls inside
	// it read it — and the answer is read per parameter object, never per declaration,
	// so one rewritten parameter costs no proof to any other.
	rewritten map[*ast.FuncDecl]map[*types.Var]bool
	// completion memoizes the completion premise of the straight-line composition per
	// operation node, so an operation composes a subtree a nested operation already
	// walked instead of walking it a second time.
	completion map[ast.Node]bool
	// literalSeeds marks the package constants whose own declaration writes one
	// integer literal directly, so a seeded forward reads the seed's provenance off
	// that declaration instead of off the value the checker recovered for it. It is
	// built while the scan helpers are indexed, once per defining file, and
	// AnalyzePackage shares one index of the whole selection across its prepared
	// analyzers, so a caller in one file reads a constant another file declares. A
	// missing key states no literal the rules can vouch for.
	literalSeeds map[*types.Const]bool
	// normalizeHelpers maps each free function this file declares with a body that
	// is exactly one of the two modeled normalization shapes to the recognized
	// form of that body, so the composer publishes a helper's proof from this
	// index without recognizing the body again, and a forwarded call resolves its
	// callee by this object identity and reuses that shape's assumptions without
	// any per-caller scan of the declarations.
	// Recognition is side-effect-free, so building this index classifies no body
	// and sets no flag. Only this file's own tree contributes, which is what keeps
	// the forwarded normalization same-file only.
	normalizeHelpers map[*types.Func]normalizeForm
	// modelsMathBits indicates an eligible import binding.
	modelsMathBits bool
	// bindsFmtImport indicates that this file's import specifications bind one
	// unambiguous qualifier to the path "fmt", which the formatted switch fallback
	// needs.
	bindsFmtImport bool
	// bindsStringsImport indicates that this file's import specifications bind one
	// unambiguous qualifier to the path "strings", which the fixed affix rule needs.
	bindsStringsImport bool
	// bindsAtomicImport indicates that this file's import specifications bind one
	// unambiguous qualifier to the path "sync/atomic", which the atomic load rule
	// needs.
	bindsAtomicImport bool
	// bindsUTF8Import indicates that this file's import specifications bind one
	// unambiguous qualifier to the path "unicode/utf8", which the bounded byte
	// validator's optional validity rejection needs.
	bindsUTF8Import bool
	// bindsHexImport indicates that this file's import specifications bind one
	// unambiguous qualifier to the path "encoding/hex", which the hex encode
	// wrapper needs.
	bindsHexImport bool
	// atomicFields maps the checker's own field object of every field this file's
	// struct declarations name to that field's declaration, resolved through the
	// definition of each field's name, so the rules that read a same-file field
	// declaration — the atomic rules and the imported pointer setter form — read
	// the qualifier the source spells without guessing from a name. Only this
	// file's own tree contributes, which is what keeps those reads same-file
	// only, and the index is built for every file with imports.
	atomicFields map[*types.Var]*ast.Field
	// atomicFile is this file's own tree, kept alongside atomicFields for the
	// rules that read an import binding: bindsImportSpec reads this tree to
	// refuse an ambiguous import of a package one of those rules models.
	atomicFile *ast.File
	// importBindings memoizes bindsImportSpec per path, so repeated store
	// declarations in one file scan the import list once per path.
	importBindings map[string]bool
	// modeledOperation records whether any operation of an unloaded import
	// contributed to a conditional bound, through the modeled operations or a
	// formatted fallback.
	modeledOperation bool
	// cumulative records the per-entry work each direct statement of a proved loop
	// body performs, and the operations of a proved halving loop, keyed by the
	// node each belongs to — a statement node or, for one halving guard, the
	// condition's own expression node. Every node belongs to at most one loop body,
	// so one key holds one fact.
	cumulative map[ast.Node]*Cumulative
	// scanShapes records the proved shape of each first-match indexed scan whose
	// loop body is exactly the equality form's one if handing back its index or the
	// skip form's if-over-continue with the match return following it, keyed by the
	// declaration the scan belongs to. add reads the record when it appends that
	// declaration's result, so a scan whose narrower shape was never proved indexes
	// no counts.
	scanShapes map[*ast.FuncDecl]firstMatchShape
	// firstMatch indexes the conditional statement counts of one proved scan under
	// each of its statement nodes, so the results for exactly those nodes carry the
	// counts. It is built lazily, only when a proved scan is added, and never for any
	// other node.
	firstMatch map[ast.Node]*FirstMatchWork
	// validity memoizes the shared semantic premise of each declaration this
	// analyzer's rules read, so the dependency walk over a declaration's own syntax
	// runs once instead of once per rule that asks. A package whose broken indexes
	// hold nothing answers the premise with lookups alone and leaves the map
	// unallocated.
	validity map[*ast.FuncDecl]validityFact
	// results accumulates the report's results in discovery order.
	results []Result
	// packageMode reports that the evidence came from one go/types run over a
	// selection of files of one package. It is false for Analyze, which checks one
	// file as an isolated package, and the report states whichever boundary applies.
	packageMode bool
	// Only an intact active directory can rule out unchecked shadows.
	settled map[string]string
}

// Analyze classifies the time complexity of the operations one discovered file
// contains.
//
// The file must be a complete discovery result whose first node is the file
// itself. A result that did not parse completely, or that carries no file node,
// fails with an error and produces no results: an incomplete tree holds
// parser-recovered nodes whose shapes and positions are not proof of anything, so
// classifying them would be worse than refusing.
//
// Analyze never reads the file system, never resolves an import from source,
// never executes analyzed code, never mutates the file it was given, and retains
// no state between calls. It is safe to call concurrently on distinct files.
func Analyze(file syntax.File) (Report, error) {
	return analyze(file, nil)
}

// Collect type dependencies only for callers that request them.
func analyze(file syntax.File, usage *FileUsage) (Report, error) {
	parsed, err := validatedTree(file)
	if err != nil {
		return Report{}, err
	}
	fset := file.TokenFileSet()
	if fset == nil {
		return Report{}, fmt.Errorf("gobigo: %s: the discovery result carries no token file; type evidence "+
			"cannot be gathered", file.Path)
	}

	a := newAnalyzer(file, collectEvidence(parsed, fset), map[*types.Func]bool{}, map[methodSlot]methodEntry{},
		map[*types.Func]scanHelper{}, map[*types.Const]bool{}, newWordChain(), newTableChain(), newWrapperChain())
	indexBrokenTypes(fset, parsed, a.evidence, a.problems)
	// Close the broken-name index over the declarations that read a faulty one
	// before any leaf, method or scan helper is indexed, so every proof below reads
	// the closed indexes.
	propagateBrokenDependencies(a.evidence, []*ast.File{parsed})
	a.modelsMathBits = modelsMathBitsImport(parsed)
	a.indexScalarLeaves(parsed)
	a.indexMethods(parsed)
	a.indexScanHelpers(parsed)
	// The normalization helper index is this file's alone, and it runs where the
	// other helper indexes run so the premise a helper is admitted under reads the
	// closed indexes. A helper declared in another file of a selection is never
	// indexed here, which is what keeps a forwarded normalization same-file only.
	a.indexNormalizeHelpers(parsed)
	a.classify(parsed)
	if usage != nil {
		collectUsage(a, parsed, usage)
	}
	return a.report(file), nil
}

// validatedTree returns the file's own syntax tree, refusing a result that holds
// no tree and a tree that did not parse completely.
func validatedTree(file syntax.File) (*ast.File, error) {
	parsed, err := fileTree(file)
	if err != nil {
		return nil, err
	}
	if !file.Complete {
		return nil, fmt.Errorf("gobigo: %s: the file did not parse completely; an incomplete tree "+
			"supports no classification", file.Path)
	}
	return parsed, nil
}

// Only the helper indexes and checker bindings can be shared between files.
// Keep syntax nodes, diagnostics and classifications local to each analyzer.
func newAnalyzer(file syntax.File, ev evidence, scalarLeaves map[*types.Func]bool,
	methods map[methodSlot]methodEntry, scanHelpers map[*types.Func]scanHelper,
	literalSeeds map[*types.Const]bool, transforms *wordChain, tables *tableChain, wrappers *wrapperChain,
) *analyzer {
	a := &analyzer{
		evidence:     ev,
		nodes:        make(map[ast.Node]*syntax.Node, len(file.Nodes)),
		statements:   map[ast.Stmt]classification{},
		expressions:  map[ast.Expr]classification{},
		declarations: map[*ast.FuncDecl]classification{},
		scalarLeaves: scalarLeaves,
		methods:      methods,
		scanHelpers:  scanHelpers,
		literalSeeds: literalSeeds,
		transforms:   transforms,
		tables:       tables,
		wrappers:     wrappers,
		cumulative:   map[ast.Node]*Cumulative{},
		rewritten:    map[*ast.FuncDecl]map[*types.Var]bool{},
		completion:   map[ast.Node]bool{},
	}
	a.problems = indexProblems(ev)
	// Import bindings and the field index, keyed by the
	// checker's own field object, are taken from this file's own tree and
	// never from another file of the selection. A result holding no tree binds
	// nothing.
	parsed, treeErr := fileTree(file)
	hasTree := treeErr == nil
	if hasTree {
		a.bindsFmtImport = bindsImportSpec(parsed, fmtPath)
		a.bindsStringsImport = bindsImportSpec(parsed, stringAffixPath)
		a.bindsAtomicImport = bindsImportSpec(parsed, atomicPath)
		a.bindsUTF8Import = bindsImportSpec(parsed, utf8Path)
		a.bindsHexImport = bindsImportSpec(parsed, hexEncodePath)
		// The field index and this file's tree are shared by every rule that reads
		// a same-file field declaration or an import binding — the atomic rules
		// and the imported pointer setter form — so both are built for every file
		// with imports. The atomic operations stay gated on bindsAtomicImport at
		// their own entry points, and a file without imports has nothing for
		// either rule to read.
		if len(parsed.Imports) > 0 {
			a.atomicFields = indexAtomicFields(parsed, a.evidence.defs)
			a.atomicFile = parsed
		}
	}
	if candidates := a.index(file.Nodes); candidates > 0 {
		a.results = make([]Result, 0, candidates)
	}
	return a
}

// indexAtomicFields maps the checker's own field object of every field this
// file's struct declarations name to that field's declaration. Each name is
// resolved through the checker's definition, so the key is the field a selection
// denotes and never that name's spelling: the names of one grouped declaration
// each resolve to their own field object, all holding that one declaration. A
// blank or embedded name declares no keyed object, and a struct in another file
// of the selection contributes nothing, which is what keeps the atomic load rule
// same-file only.
func indexAtomicFields(parsed *ast.File, defs map[*ast.Ident]types.Object) map[*types.Var]*ast.Field {
	index := map[*types.Var]*ast.Field{}
	ast.Inspect(parsed, func(n ast.Node) bool {
		structure, ok := n.(*ast.StructType)
		if !ok || structure == nil || structure.Fields == nil {
			return true
		}
		for _, field := range structure.Fields.List {
			for _, name := range field.Names {
				if name.Name == "_" {
					continue
				}
				object, ok := defs[name].(*types.Var)
				if ok && object != nil {
					index[object] = field
				}
			}
		}
		return true
	})
	return index
}

// fileTree returns the file's own *ast.File from its discovery result.
//
// The tree is discovery's, not a reparse: every node a result reports is a node
// this tree holds, which is what lets Result.Target be the exact *syntax.Node
// discovery produced.
func fileTree(file syntax.File) (*ast.File, error) {
	if len(file.Nodes) == 0 || file.Nodes[0] == nil {
		return nil, fmt.Errorf("gobigo: %s: the discovery result has no nodes; nothing to analyze", file.Path)
	}
	root, ok := file.Nodes[0].Node.(*ast.File)
	if !ok || root == nil {
		return nil, fmt.Errorf("gobigo: %s: the discovery result has no file root; nothing to analyze", file.Path)
	}
	return root, nil
}

// index keeps the first discovery record for each node. It also estimates
// the number of results so classification can append in discovery order.
// Only classification decides which results to emit.
func (a *analyzer) index(nodes []*syntax.Node) int {
	candidates := 0
	skipUntil := 0
	for _, node := range nodes {
		if node == nil || node.Node == nil {
			continue
		}
		if _, exists := a.nodes[node.Node]; exists {
			continue
		}
		a.nodes[node.Node] = node
		// Type syntax can contain binary expressions. Index the entire
		// subtree for lookup but reserve no result slots for its contents.
		if node.Range.Start.Offset < skipUntil {
			continue
		}
		switch kind := node.Node.(type) {
		case *ast.GenDecl:
			// A local declaration already has a DeclStmt.
			if node.Func == nil {
				candidates++
			}
		case *ast.FuncType, *ast.StructType, *ast.InterfaceType, *ast.ArrayType, *ast.MapType, *ast.ChanType:
			skipUntil = node.Range.End.Offset
		case *ast.FuncDecl, *ast.FuncLit, *ast.CallExpr, *ast.BinaryExpr:
			candidates++
		case ast.Stmt:
			if !isStructural(kind) {
				candidates++
			}
		}
	}
	return candidates
}

// add appends one result for a discovered node.
//
// A confident classification is refused for a node the type checker reported a
// problem inside: a subtree that does not type-check has no established cost, so
// the result fails closed there. An already-unsupported classification keeps its
// specific reason, which is more useful than the substitution.
func (a *analyzer) add(node *syntax.Node, kind TargetKind, name string, class classification) {
	if node == nil {
		return
	}
	if class.supported() && a.unsound(node) {
		class = unknown("the operation is inside a subtree the type checker reported a problem for, so " +
			"its cost is not classified")
	}
	// The statement counts of a proved scan hang on its three statement nodes, so
	// they are indexed when the declaration's result is appended, before the walk
	// reaches them.
	if class.search != nil && kind == TargetFunction {
		a.indexFirstMatch(node.Node, class.search)
	}
	a.results = append(a.results, Result{
		Target:       node,
		Kind:         kind,
		Name:         name,
		Time:         class.bound,
		Reason:       class.reason,
		Trips:        class.trips,
		Cumulative:   class.cumulative,
		Halving:      class.halving,
		NestedRanges: class.nested,
		Indexed:      class.indexed,
		Triangular:   class.triangular,
		Search:       class.search,
		Amortized:    class.amortized,
		Optimization: class.optimization,
		Space:        class.space,
		firstMatch:   a.firstMatch[node.Node],
	})
}

// Keep a separate sorted copy of offsets so the report preserves diagnostic order.
type problemIndex struct {
	// Offsets may repeat when several errors share a position.
	offsets []int
	// An unlocated problem can affect the entire file.
	invalid bool
}

// A clean file needs no offset storage.
func indexProblems(ev evidence) problemIndex {
	if !ev.illTyped || len(ev.problems) == 0 {
		return problemIndex{}
	}
	index := problemIndex{offsets: make([]int, len(ev.problems))}
	for j, found := range ev.problems {
		if !found.Position.Valid() {
			return problemIndex{invalid: true}
		}
		index.offsets[j] = found.Position.Offset
	}
	slices.Sort(index.offsets)
	return index
}

// The first offset at or after start decides containment in [start, end).
func (i problemIndex) contains(start, end int) bool {
	at, _ := slices.BinarySearch(i.offsets, start)
	return at < len(i.offsets) && i.offsets[at] < end
}

// offsetsIn holds the diagnostics of one physical range, in order, as a window
// over the sorted offsets. An unlocated diagnostic is not in any range, so a
// caller that has to place each one tests invalid first.
func (i problemIndex) offsetsIn(start, end int) []int {
	at, _ := slices.BinarySearch(i.offsets, start)
	stop := at
	for stop < len(i.offsets) && i.offsets[stop] < end {
		stop++
	}
	return i.offsets[at:stop]
}

// A missing range cannot exclude any diagnostics. A valid range excludes
// errors in sibling declarations and unrelated statements.
func (a *analyzer) unsound(node *syntax.Node) bool {
	if !a.evidence.illTyped || len(a.evidence.problems) == 0 {
		return false
	}
	if a.problems.invalid || node == nil || !node.Range.Valid() {
		return true
	}
	return a.problems.contains(node.Range.Start.Offset, node.Range.End.Offset)
}

// report assembles the analysis report.
func (a *analyzer) report(file syntax.File) Report {
	report := Report{
		Path:             file.Path,
		Results:          a.results,
		IllTyped:         a.evidence.illTyped,
		ModeledOperation: a.modeledOperation,
	}
	for _, problem := range a.evidence.problems {
		report.TypeErrors = append(report.TypeErrors, formatProblem(problem))
	}
	report.Limitations = a.limitations()
	return report
}

// limitations states what the analysis could not establish about the file.
//
// The evidence boundary is always stated first, because it bounds every result in
// the report: whatever the checker saw, it saw with no importer installed, so a
// claim about a predeclared identifier or an imported package is only as strong
// as that selection's own view of it.
func (a *analyzer) limitations() []string {
	limitations := []string{a.evidenceScope()}
	if len(a.evidence.unresolvedImports) > 0 {
		imports := strings.Join(a.evidence.unresolvedImports, ", ")
		// A modeled operation can contribute a conditional bound even
		// though the package was never loaded.
		dependents := "no imported dependency is loaded, so the operations that depend on one are unknown"
		if !a.packageMode {
			dependents = "every import is outside this isolated analysis, so the operations that depend on one are unknown"
		}
		if a.modeledOperation {
			dependents = "modeled operations contribute to conditional bounds and all other import-dependent work is unknown"
		}
		limitations = append(limitations, fmt.Sprintf("imports were not loaded: %s; %s", imports, dependents))
	}
	if a.evidence.illTyped {
		limitations = append(limitations,
			"the type checker reported problems in the file's own code; operations in an affected subtree are "+
				"not classified, and the problems are listed in TypeErrors")
	}
	return limitations
}

// State exactly which sources contributed to the type evidence.
func (a *analyzer) evidenceScope() string {
	if !a.packageMode {
		return "evidence is single-file: the file was type-checked as an isolated package with no importer " +
			"installed, so no result claims a package-wide property, and a claim depending on an identifier or an " +
			"imported package the file cannot settle is conditional"
	}
	return "the selected package files were checked together without loading imports or other files"
}

// formatProblem renders one type problem with its position when one is known.
func formatProblem(problem problem) string {
	if !problem.Position.Valid() {
		return problem.Message
	}
	return fmt.Sprintf("line %d, column %d: %s", problem.Position.Line, problem.Position.Column, problem.Message)
}
