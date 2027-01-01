package analysis

import (
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"
	"slices"
	"sort"

	"github.com/hirebrianm/gobigo/internal/syntax"
)

// AnalyzePackage checks complete files in one directory and package.
// The caller selects the files and supplies their shared file set from
// syntax.DiscoverTogether. No imports or additional sources are loaded.
//
// The checker sees trees in path order. Reports follow the input order,
// retain the original nodes and use physical positions. A type error is
// a finding. An invalid selection returns no reports and an error.
//
// The caller may supply an arbitrary subset of the package, so the reports
// keep the unchecked-sibling wording for the built-ins. AnalyzeDirectory is
// the entry point for the complete active set of one directory.
func AnalyzePackage(files []syntax.File, fset *token.FileSet) ([]Report, error) {
	return checkPackage(files, fset, false)
}

// Only the directory loader can attest that the selection is complete.
func checkPackage(files []syntax.File, fset *token.FileSet, complete bool) ([]Report, error) {
	selected, order, err := selectPackage(files, fset)
	if err != nil {
		return nil, err
	}
	shared := newEvidence()
	// One owner per token file, built once, so a diagnostic is attributed by a map
	// lookup instead of a walk over the whole selection.
	owners := make(map[*token.File]*packageFile, len(selected))
	for index := range selected {
		owners[selected[index].owning] = &selected[index]
	}
	trees := make([]*ast.File, 0, len(selected))
	for _, index := range order {
		trees = append(trees, selected[index].parsed)
	}
	typeCheck(fset, &shared, selected[order[0]].parsed.Name.Name, trees, func(err error) {
		attribute(owners, fset, selected, err)
	})
	// Index every file of the selection before any leaf, method or scan helper is
	// indexed and before any proof runs, so resolution never depends on declaration
	// or file order. Each analyzer checks its own declarations with its own syntax
	// and diagnostics.
	prepared := make([]*analyzer, len(selected))
	leaves := map[*types.Func]bool{}
	methods := map[methodSlot]methodEntry{}
	helpers := map[*types.Func]scanHelper{}
	seeds := map[*types.Const]bool{}
	transforms := newWordChain()
	tables := newTableChain()
	wrappers := newWrapperChain()
	for _, index := range order {
		prepared[index] = preparePackageFile(fset, &selected[index], shared, leaves, methods, helpers,
			seeds, transforms, tables, wrappers)
	}
	// Close the broken-name index over the declarations that read a faulty one only
	// once every file of the selection is indexed, so the closure never depends on
	// declaration or file order.
	propagateBrokenDependencies(shared, trees)
	// File preparation can add import diagnostics. Wait for every file
	// before settling shadows, including for scans indexed below.
	var settled map[string]string
	if complete {
		bound := boundNames(selected, shared)
		if directorySettled(selected, bound) {
			settled = activeSetEvidence(bound)
		}
	}
	// Build the leaf index before any scan helper or method index, so a forwarded
	// call resolves its callee against the whole selection, and after the
	// broken-name closure, so a leaf body reads the closed indexes exactly as the
	// proofs below do. The leaf pass also registers each candidate on the one
	// transform chain, the one table chain and the one wrapper chain the whole
	// selection shares, before any of them is proved, so a chain crosses a file
	// boundary in either direction. None of the three proofs runs here: each waits
	// for the first call that needs one.
	for _, index := range order {
		prepared[index].settled = settled
		prepared[index].indexScalarLeaves(selected[index].parsed)
	}
	for _, index := range order {
		// The method index reads the same proofs the composer runs, so it waits for
		// the broken-name index above exactly as the scan helpers do: a wrapper in
		// one file has to see the conversion and any duplicate every file of the
		// selection holds, whatever the order.
		prepared[index].indexMethods(selected[index].parsed)
		prepared[index].indexScanHelpers(selected[index].parsed)
		// The normalization helper index stays this file's alone, so a forwarded
		// normalization is same-file only, but it reads the closed premise like the
		// indexes beside it.
		prepared[index].indexNormalizeHelpers(selected[index].parsed)
	}
	reports := make([]Report, len(files))
	for index := range selected {
		prepared[index].classify(selected[index].parsed)
		reports[index] = prepared[index].report(selected[index].file)
		if settled != nil {
			for position := range reports[index].Results {
				settleActiveSetAssumption(&reports[index].Results[position].Time, settled)
			}
		}
	}
	scopeBuiltInAssumptions(reports)
	return reports, nil
}

// The caller may supply a subset of the package. A proof can only
// rule out shadowing in the files the checker actually saw.
const (
	packageLenShadowAssumption      = "no unchecked source shadows the built-in slice length operation"
	packageLenNamedShadowAssumption = "no file outside the checked set shadows the predeclared len"
	packageCapShadowAssumption      = "no file outside the checked set shadows the predeclared cap"
	packageNilShadowAssumption      = "no file outside the checked set shadows the predeclared nil"
	packageMinShadowAssumption      = "no file outside the checked set shadows the predeclared min"
	packageMaxShadowAssumption      = "no file outside the checked set shadows the predeclared max"
)

// Adjust reports after classification so the same rules apply in both
// modes. Counts, search cases and advice retain the bound’s assumptions.
func scopeBuiltInAssumptions(reports []Report) {
	for index := range reports {
		for position := range reports[index].Results {
			report := &reports[index].Results[position]
			report.Time.Assumptions = scopeAssumptions(report.Time.Assumptions)
			if report.Space != nil {
				scopeSpaceAssumptions(report.Space)
			}
			if report.Indexed != nil {
				report.Indexed.Assumptions = scopeAssumptions(report.Indexed.Assumptions)
			}
			if report.Triangular != nil {
				report.Triangular.Assumptions = scopeAssumptions(report.Triangular.Assumptions)
			}
			if report.Search != nil {
				report.Search.Assumptions = scopeAssumptions(report.Search.Assumptions)
			}
			if report.Optimization != nil {
				report.Optimization.Assumptions = scopeAssumptions(report.Optimization.Assumptions)
			}
		}
	}
}

// Restate the built-in preconditions of every measure of one storage record, so
// the conditions a conditional storage record rests on read the same as the
// conditions the declaration's own time bound states. A record whose measures
// name no built-in shadow comes back untouched, and each measure is given its
// own list because the translation clones before it rewrites one.
func scopeSpaceAssumptions(space *Space) {
	space.Additional.Assumptions = scopeAssumptions(space.Additional.Assumptions)
	space.Output.Assumptions = scopeAssumptions(space.Output.Assumptions)
	if space.Total != nil {
		space.Total.Assumptions = scopeAssumptions(space.Total.Assumptions)
	}
	if space.Stack != nil {
		space.Stack.Assumptions = scopeAssumptions(space.Stack.Assumptions)
	}
	if space.CumulativeAllocation != nil {
		space.CumulativeAllocation.Assumptions = scopeAssumptions(space.CumulativeAllocation.Assumptions)
	}
}

// Translate only the known built-in preconditions. Preserve the input
// slice in case another record shares it: clone once the first known
// translation is found, and return the original when there is none.
func scopeAssumptions(list []string) []string {
	var scoped []string
	for position, assumption := range list {
		var restated string
		switch assumption {
		case lenShadowAssumption:
			restated = packageLenShadowAssumption
		case lenNamedShadowAssumption:
			restated = packageLenNamedShadowAssumption
		case capShadowAssumption:
			restated = packageCapShadowAssumption
		case minShadowAssumption:
			restated = packageMinShadowAssumption
		case maxShadowAssumption:
			restated = packageMaxShadowAssumption
		case nilShadowAssumption:
			restated = packageNilShadowAssumption
		default:
			continue
		}
		if scoped == nil {
			scoped = slices.Clone(list)
		}
		scoped[position] = restated
	}
	if scoped == nil {
		return list
	}
	return scoped
}

// isLenNamedShadowAssumption reports whether one value is the len precondition,
// in the wording of either scope. The cap and unnamed variants are not it.
func isLenNamedShadowAssumption(assumption string) bool {
	return assumption == lenNamedShadowAssumption || assumption == packageLenNamedShadowAssumption
}

// Keep diagnostics, imports and source positions local to their file.
type packageFile struct {
	file     syntax.File
	parsed   *ast.File
	owning   *token.File
	imports  []syntax.Range
	evidence evidence
}

// Validate the input and sort indices so the caller's slice stays intact.
func selectPackage(files []syntax.File, fset *token.FileSet) ([]packageFile, []int, error) {
	if len(files) == 0 {
		return nil, nil, errors.New("gobigo: no files were selected; there is nothing to analyze")
	}
	if fset == nil {
		return nil, nil, errors.New("gobigo: the selection carries no file set; type evidence cannot be gathered")
	}
	selected := make([]packageFile, 0, len(files))
	seen := make(map[string]bool, len(files))
	var pkg, dir string
	for _, file := range files {
		parsed, err := validatedTree(file)
		if err != nil {
			return nil, nil, err
		}
		if seen[file.Path] {
			return nil, nil, fmt.Errorf("gobigo: %s: the file is selected twice; a file is checked once per package",
				file.Path)
		}
		seen[file.Path] = true
		owning, err := fileOwning(fset, file, parsed)
		if err != nil {
			return nil, nil, err
		}
		if name := owning.Name(); name != file.Path {
			return nil, nil, fmt.Errorf("gobigo: %s: the file set resolves this tree to %s; the physical path and "+
				"the token filename must name the same file", file.Path, name)
		}
		if pkg == "" {
			pkg = parsed.Name.Name
		} else if parsed.Name.Name != pkg {
			return nil, nil, fmt.Errorf("gobigo: %s: the selection mixes package %s and package %s; one package "+
				"cannot be checked in two clauses at once", file.Path, pkg, parsed.Name.Name)
		}
		if dir == "" {
			dir = filepath.Dir(file.Path)
		} else if filepath.Dir(file.Path) != dir {
			return nil, nil, fmt.Errorf("gobigo: %s: the selection mixes the directories %s and %s; the files of one "+
				"package are checked as files of one directory", file.Path, dir, filepath.Dir(file.Path))
		}
		selected = append(selected, packageFile{
			file:    file,
			parsed:  parsed,
			owning:  owning,
			imports: importRanges(parsed, fset),
		})
	}
	order := make([]int, len(selected))
	for index := range order {
		order[index] = index
	}
	// The check order is by path so a batch is checked the same way every time and
	// never depends on the order the caller happened to list its files in. The
	// input slice itself is left untouched.
	sort.SliceStable(order, func(i, j int) bool {
		return selected[order[i]].file.Path < selected[order[j]].file.Path
	})
	return selected, order, nil
}

// Equal positions in different file sets can refer to unrelated source.
// Check the identity of the token file that owns the root.
func fileOwning(fset *token.FileSet, file syntax.File, parsed *ast.File) (*token.File, error) {
	fresh := file.TokenFileSet()
	if fresh == nil {
		return nil, fmt.Errorf("gobigo: %s: the discovery result carries no token file; type evidence "+
			"cannot be gathered", file.Path)
	}
	owning := fresh.File(parsed.Pos())
	if owning == nil {
		return nil, fmt.Errorf("gobigo: %s: the file set holds no token file for this tree; type evidence "+
			"cannot be gathered", file.Path)
	}
	if fset.File(parsed.Pos()) != owning {
		return nil, fmt.Errorf("gobigo: %s: the tree belongs to a different file set than the one supplied; type "+
			"evidence cannot be gathered across two file sets", file.Path)
	}
	return owning, nil
}

// Resolve the owning file before testing byte offsets against import ranges.
// An unlocated error cannot safely be confined to a single file.
func attribute(owners map[*token.File]*packageFile, fset *token.FileSet, selected []packageFile, err error) {
	var checkerErr types.Error
	errors.As(err, &checkerErr)
	position := physical(fset, checkerErr.Pos)
	if position.Valid() {
		if owner := owners[fset.File(checkerErr.Pos)]; owner != nil {
			if !inRanges(owner.imports, position.Offset) {
				mark(&owner.evidence, position)
			}
			return
		}
	}
	for index := range selected {
		mark(&selected[index].evidence, syntax.Position{})
	}
}

func mark(evidence *evidence, position syntax.Position) {
	evidence.illTyped = true
	evidence.problems = append(evidence.problems, newProblem(position))
}

// Each file has its own classification state, discovery nodes and import
// modeling, backed by the shared checker maps and the one leaf, method, scan
// helper, literal seed, transform chain, table chain and wrapper chain index of
// the selection.
func preparePackageFile(fset *token.FileSet, selected *packageFile, shared evidence,
	scalarLeaves map[*types.Func]bool, methods map[methodSlot]methodEntry,
	scanHelpers map[*types.Func]scanHelper, literalSeeds map[*types.Const]bool,
	transforms *wordChain, tables *tableChain, wrappers *wrapperChain,
) *analyzer {
	selected.evidence.types = shared.types
	selected.evidence.defs = shared.defs
	selected.evidence.uses = shared.uses
	selected.evidence.selections = shared.selections
	selected.evidence.brokenStructs = shared.brokenStructs
	selected.evidence.brokenTypeNames = shared.brokenTypeNames
	selected.evidence.localizedFieldFaults = shared.localizedFieldFaults
	selected.evidence.brokenConstants = shared.brokenConstants
	selected.evidence.brokenVariables = shared.brokenVariables
	selected.evidence.collectImports(selected.parsed, fset)
	a := newAnalyzer(selected.file, selected.evidence, scalarLeaves, methods,
		scanHelpers, literalSeeds, transforms, tables, wrappers)
	a.packageMode = true
	a.modelsMathBits = modelsMathBitsImport(selected.parsed)
	// Index this file's spec diagnostics into the shared maps before any method is
	// classified: a method file must see the spec diagnostics of the file that
	// declares its receiver type, and a proof must see a faulty declaration
	// anywhere in the selection.
	indexBrokenTypes(fset, selected.parsed, selected.evidence, a.problems)
	return a
}
