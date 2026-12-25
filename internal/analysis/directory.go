package analysis

import (
	"go/types"
	"slices"
	"strconv"

	"github.com/hirebrianm/gobigo/internal/packageinput"
)

// AnalyzeDirectory checks the active non-test source set one directory loader
// selected and settles what that completeness establishes for predeclared
// built-in shadowing.
//
// Settlement requires that the caller still holds exactly the set Load
// returned: [packageinput.Package.Intact] confirms the selection against the
// loader's own record, so a fabricated, truncated or substituted set keeps the
// unchecked-sibling wording, as [AnalyzePackage] does for arbitrary subsets.
// Within an intact set, a supported conditional constant bound whose only
// remaining assumption is a settled shadow becomes established with the
// active-set evidence in place of it; a bound keeping other assumptions stays
// conditional, and the min and max wording is untouched.
//
// Any type gap in the checked set, an active import of "C", a dot import, an
// import aliased nil, or a declaration binding the name nil refuses the
// settlement for the whole directory. The predeclared fixed-width scalar
// conversion keys, and the len and cap keys, settle only when the checked set
// keeps their own name free of an explicit import alias and of any declaration
// binding it; such a binding refuses its own key's settlement alone and never
// another's. The per-reference test remains the checker's own object identity: a
// reference resolved to the predeclared identifier, and never to a binding
// inside the checked set.
func AnalyzeDirectory(loaded packageinput.Package) ([]Report, error) {
	complete := loaded.Intact(loaded.Files)
	reports, selected, shared, err := checkPackage(loaded.Files, loaded.FileSet)
	if err != nil {
		return nil, err
	}
	bound := boundNames(selected, shared)
	if complete && directorySettled(selected, bound) {
		settleActiveSetAssumptions(reports, bound)
	}
	scopeBuiltInAssumptions(reports)
	return reports, nil
}

// directorySettled reports whether the checker's view of the checked set is
// complete and unclouded enough to settle any shadow assumption: no type gap
// anywhere in the selection, no cgo, dot or nil-aliased import, and no
// declaration in the selection that binds the name nil. Every other name the
// settlement covers carries its own per-name gate on top of this one.
func directorySettled(selected []packageFile, bound map[string]bool) bool {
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
	return !bound["nil"]
}

// boundNames collects, in one pass over the imports and the checker's own
// definitions of the checked set, every name the set binds in a scope: an
// explicit import alias and any declaration. A name it holds refuses that name's
// settlement alone and never another's. The declaration test reads the
// checker's own objects rather than spellings, so a struct field and a method
// keep their name in a type, never in a scope, and a function binds the name
// only when its signature carries no receiver. The cgo, dot and nil-aliased
// imports that cloud the whole view are refused by the directory gate.
func boundNames(selected []packageFile, shared evidence) map[string]bool {
	bound := map[string]bool{}
	for index := range selected {
		for _, spec := range selected[index].parsed.Imports {
			// An explicit alias binds the name in the importing file even when
			// the path stays unresolved.
			if spec.Name != nil {
				bound[spec.Name.Name] = true
			}
		}
	}
	for ident, object := range shared.defs {
		if ident == nil || object == nil || bound[ident.Name] {
			continue
		}
		switch declared := object.(type) {
		case *types.Nil, *types.Builtin:
			// The predeclared identifier itself; not a binding of the name.
		case *types.Label:
			// A label never shadows a value reference.
		case *types.Var:
			if !declared.IsField() {
				bound[ident.Name] = true
			}
		case *types.Func:
			if declared.Signature().Recv() == nil {
				bound[ident.Name] = true
			}
		default:
			// A constant, a type name, an explicitly named import and every
			// other declaration bind the name in a scope.
			bound[ident.Name] = true
		}
	}
	return bound
}

// The settled evidence states the completeness fact that replaces a built-in
// shadow assumption once the loader has supplied the whole active set: every
// active non-test Go file was checked together, so no unchecked file can
// shadow the predeclared identifier named here.
const (
	nilShadowSettledEvidence = "every active non-test Go file of the directory was checked together, " +
		"so no unchecked file can shadow the predeclared nil in this build context"
	lenShadowSettledEvidence = "every active non-test Go file of the directory was checked together, " +
		"so no unchecked file can shadow the predeclared len in this build context"
	capShadowSettledEvidence = "every active non-test Go file of the directory was checked together, " +
		"so no unchecked file can shadow the predeclared cap in this build context"
)

// conversionShadowSettledEvidence states the same completeness fact for the
// predeclared type name one supported conversion carries.
func conversionShadowSettledEvidence(name string) string {
	return "every active non-test Go file of the directory was checked together, " +
		"so no unchecked file can shadow the predeclared type " + name + " in this build context"
}

// settleActiveSetAssumptions replaces the settled shadow assumptions with the
// active-set evidence for every supported conditional constant bound that
// states one. The nil key settles under the directory gate alone, because the
// per-reference test behind it is the checker's own object identity: a binding
// inside the checked set resolves its reference away from the predeclared nil,
// so it never states the assumption to settle. Every other key, one per
// predeclared fixed-width scalar type name and one pair each for len and cap,
// settles only while its own name stays free of an explicit import alias and of
// any declaration binding it, so a binding of one name refuses its own key's
// settlement alone and never another's. A bound that keeps other assumptions,
// including a conversion to a non-scalar such as string, stays conditional; a
// bound whose settled keys were its only assumptions becomes established.
func settleActiveSetAssumptions(reports []Report, bound map[string]bool) {
	settled := map[string]string{nilShadowAssumption: nilShadowSettledEvidence}
	for _, name := range predeclaredScalarTypeNames() {
		if bound[name] {
			continue
		}
		settled[conversionTypeShadowAssumption(name)] = conversionShadowSettledEvidence(name)
	}
	if !bound["len"] {
		settled[lenShadowAssumption] = lenShadowSettledEvidence
		settled[lenNamedShadowAssumption] = lenShadowSettledEvidence
	}
	if !bound["cap"] {
		settled[capShadowAssumption] = capShadowSettledEvidence
	}
	for index := range reports {
		for position := range reports[index].Results {
			settleActiveSetAssumption(&reports[index].Results[position].Time, settled)
		}
	}
}

// settleActiveSetAssumption settles one bound: a supported conditional Θ(1)
// with real evidence whose stated assumptions include a settled shadow key.
// The typed kind, growth class and assumption keys select the bound; no reason
// text is read. Each settled key is replaced by the evidence naming its
// built-in; every other assumption, such as the map entry count, is kept.
func settleActiveSetAssumption(bound *Bound, settled map[string]string) {
	if bound.Kind != Theta || !hasEvidence(bound.Evidence) ||
		bound.Certainty != CertaintyConditional ||
		bound.Growth != GrowthConstant || bound.Expression != "1" {
		return
	}
	rest := make([]string, 0, len(bound.Assumptions))
	var evidence []string
	for _, assumption := range bound.Assumptions {
		if replacement, ok := settled[assumption]; ok {
			evidence = append(evidence, replacement)
			continue
		}
		rest = append(rest, assumption)
	}
	if len(evidence) == 0 {
		return
	}
	bound.Evidence = append(slices.Clone(bound.Evidence), evidence...)
	if len(rest) == 0 {
		bound.Certainty = CertaintyEstablished
		bound.Assumptions = nil
		return
	}
	bound.Assumptions = rest
}
