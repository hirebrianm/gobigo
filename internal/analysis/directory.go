package analysis

import (
	"go/ast"
	"go/types"
	"slices"
	"strconv"

	"github.com/hirebrianm/gobigo/internal/packageinput"
)

// AnalyzeDirectory checks the active non-test source set one directory loader
// selected and settles what that completeness establishes for nil checks.
//
// Settlement requires that the caller still holds exactly the set Load
// returned: [packageinput.Package.Intact] confirms the selection against the
// loader's own record, so a fabricated, truncated or substituted set keeps the
// unchecked-sibling wording, as [AnalyzePackage] does for arbitrary subsets.
// Within an intact set, a supported conditional constant bound whose only
// remaining assumption is the nil shadow becomes established with the
// active-set evidence in place of it; a bound keeping other assumptions stays
// conditional, and the len, cap, min and max wording is untouched.
//
// Any type gap in the checked set, an active import of "C", a dot import, an
// import aliased nil, or a declaration binding the name nil refuses the
// settlement for the whole directory. The per-reference test remains the
// checker's own object identity: a reference resolved to the predeclared nil.
func AnalyzeDirectory(loaded packageinput.Package) ([]Report, error) {
	complete := loaded.Intact(loaded.Files)
	reports, selected, shared, err := checkPackage(loaded.Files, loaded.FileSet)
	if err != nil {
		return nil, err
	}
	if complete && directorySettled(selected, shared) {
		settleNilShadowAssumptions(reports)
	}
	scopeBuiltInAssumptions(reports)
	return reports, nil
}

// directorySettled reports whether the checker's view of the checked set is
// complete and unclouded enough to settle the nil-shadow assumption: no type
// gap anywhere in the selection, no cgo, dot or nil-aliased import, and no
// declaration in the selection that binds the name nil.
func directorySettled(selected []packageFile, shared evidence) bool {
	for index := range selected {
		// A type gap anywhere in the package clouds every resolution the
		// settlement rests on, including in a file used only as context.
		if len(selected[index].evidence.problems) > 0 {
			return false
		}
		for _, spec := range selected[index].parsed.Imports {
			// A cgo file is transformed outside this analysis, a dot import
			// leaves part of the file scope beyond the checker's view, and an
			// alias binds the name in the importing file even when the nil
			// importer leaves the path unresolved.
			if path, err := strconv.Unquote(spec.Path.Value); err == nil && path == "C" {
				return false
			}
			if spec.Name != nil && (spec.Name.Name == "." || spec.Name.Name == "nil") {
				return false
			}
		}
	}
	return !bindsNilName(shared.defs)
}

// bindsNilName reports whether any declaration in the checked set binds the
// name nil to an object other than the predeclared identifier, which keeps the
// package's nil view conditional. The test reads the checker's own objects
// rather than spellings: a struct field and a method keep their name in a
// type, never in a scope, so they do not bind it for references, and a
// function binds the name only when its signature carries no receiver.
func bindsNilName(defs map[*ast.Ident]types.Object) bool {
	for ident, object := range defs {
		if ident == nil || ident.Name != "nil" || object == nil {
			continue
		}
		switch declared := object.(type) {
		case *types.Nil:
			// The predeclared identifier itself; not a binding of the name.
		case *types.Label:
			// A label never shadows a value reference.
		case *types.Var:
			if !declared.IsField() {
				return true
			}
		case *types.Func:
			if declared.Signature().Recv() == nil {
				return true
			}
		default:
			// A constant, a type name, an explicitly named import and every
			// other declaration bind the name in a scope.
			return true
		}
	}
	return false
}

// nilShadowSettledEvidence states the completeness fact that replaces the
// nil-shadow assumption once the loader has supplied the whole active set.
const nilShadowSettledEvidence = "every active non-test Go file of the directory was checked together, " +
	"so no unchecked file can shadow the predeclared nil in this build context"

// settleNilShadowAssumptions replaces the nil-shadow assumption with the
// active-set evidence for every supported conditional constant bound that
// states it. A bound that keeps other assumptions stays conditional; a bound
// whose only remaining assumption was the nil shadow becomes established.
func settleNilShadowAssumptions(reports []Report) {
	for index := range reports {
		for position := range reports[index].Results {
			settleNilShadowAssumption(&reports[index].Results[position].Time)
		}
	}
}

// settleNilShadowAssumption settles one bound: a supported conditional Θ(1)
// with real evidence whose stated assumptions include the nil-shadow key.
// The typed kind, growth class and assumption key select the bound; no reason
// text is read.
func settleNilShadowAssumption(bound *Bound) {
	if bound.Kind != Theta || !hasEvidence(bound.Evidence) ||
		bound.Certainty != CertaintyConditional ||
		bound.Growth != GrowthConstant || bound.Expression != "1" ||
		!slices.Contains(bound.Assumptions, nilShadowAssumption) {
		return
	}
	rest := make([]string, 0, len(bound.Assumptions)-1)
	for _, assumption := range bound.Assumptions {
		if assumption != nilShadowAssumption {
			rest = append(rest, assumption)
		}
	}
	bound.Evidence = append(slices.Clone(bound.Evidence), nilShadowSettledEvidence)
	if len(rest) == 0 {
		bound.Certainty = CertaintyEstablished
		bound.Assumptions = nil
		return
	}
	bound.Assumptions = rest
}
