package analysis

import (
	"go/ast"
	"strings"
)

// Optimization describes an alternative for a verified declaration.
// Its costs never enter the analysis or budget for the original code.
type Optimization struct {
	// Size is the dimension of the original time proof.
	Size Dimension
	// Improvement describes the alternative under its cost model.
	Improvement string
	// Tradeoff states the storage cost and the overflow caveat the alternative carries.
	Tradeoff string
	// Prerequisites names the conditions the alternative would require and the shape it
	// suits, and withholds any promised speedup.
	Prerequisites string
	// Assumptions is the one precondition the original bound rests on, which the guidance
	// references and never withdraws.
	Assumptions []string
	// Evidence names the facts the guidance's equivalence claims rest on.
	Evidence []string
	// decl identifies the exact function checked by the analyzer.
	decl *ast.FuncDecl
}

// OptimizationAdvice requires the original declaration and a matching
// conditional time bound. All consumers use this check.
func (r Result) OptimizationAdvice() *Optimization {
	if r.Optimization == nil || r.Kind != TargetFunction || strings.TrimSpace(r.Name) == "" ||
		!guidanceTiesToResult(r.Optimization, r) ||
		!r.Time.ValidTriangularTime() || r.Optimization.Size != r.Time.Dimension ||
		!r.Optimization.Valid() {
		return nil
	}
	return r.Optimization
}

func guidanceTiesToResult(guidance *Optimization, r Result) bool {
	if guidance.decl == nil || r.Target == nil {
		return false
	}
	decl, ok := r.Target.Node.(*ast.FuncDecl)
	return ok && decl == guidance.decl && decl.Name != nil && decl.Name.Name == r.Name
}

// Valid checks the advice fields and their supporting evidence.
func (g Optimization) Valid() bool {
	if !plausibleDimension(g.Size) ||
		len(g.Assumptions) != 1 || !isLenNamedShadowAssumption(g.Assumptions[0]) ||
		!hasEvidence(g.Evidence) {
		return false
	}
	return strings.TrimSpace(g.Improvement) != "" &&
		strings.TrimSpace(g.Tradeoff) != "" &&
		strings.TrimSpace(g.Prerequisites) != ""
}

// guidanceThirdSymbol is the last-resort distinct symbol for the guidance, used only
// when the source already spends both d and k on the parameter and the size local.
const guidanceThirdSymbol = "m"

// The caller has verified both the comparison count and the time bound.
func optimizationGuidance(fact Triangular, declaration *ast.FuncDecl) Optimization {
	return Optimization{
		Size:          fact.Size,
		Improvement:   optimizationImprovement(fact.Size.Symbol),
		Tradeoff:      optimizationTradeoff(guidanceDistinctSymbol(fact.Size.Name, fact.Size.Symbol)),
		Prerequisites: optimizationPrerequisites(),
		Assumptions:   []string{triangularAssumption},
		Evidence:      optimizationEvidence(),
		decl:          declaration,
	}
}

// guidanceDistinctSymbol names the distinct count the guidance states its auxiliary
// storage in. It reuses the map proof's d-then-k convention, but the guidance also
// sees the size local beside the parameter, so it avoids that name too and falls back
// once more when the source already spends both d and k, so one letter never names two
// different quantities at once.
func guidanceDistinctSymbol(parameterName, sizeSymbol string) string {
	for _, symbol := range []string{mapDimensionSymbol, mapFallbackSymbol, guidanceThirdSymbol} {
		if symbol != parameterName && symbol != sizeSymbol {
			return symbol
		}
	}
	return guidanceThirdSymbol
}

func optimizationImprovement(symbol string) string {
	return "A one-pass frequency map takes expected O(1 + " + symbol + ") time under uniform hashing " +
		"and expected amortized constant-time map operations. Add each value's prior frequency " +
		"before incrementing it to count every matching pair once."
}

func optimizationTradeoff(symbol string) string {
	return "Instead of the original's constant storage, the map holds one entry per distinct value: " +
		"Θ(1 + " + symbol + ") auxiliary storage, where " + symbol + " = the number of distinct input values. " +
		"Each stored frequency fits. The same int result is returned even if the pair total overflows. " +
		"Go promises no worst-case map bound or guaranteed speedup."
}

func optimizationPrerequisites() string {
	return "Use this only for the count, with built-in len and make, enough memory and " +
		"successful allocation of a fresh table. It reads the same stable input in order and leaves it " +
		"unchanged, with no mutation through an alias and no side effect to preserve. " +
		"Nil, empty, and single-element inputs return zero."
}

// optimizationEvidence names the facts the equivalence claims rest on, one clause per fact.
func optimizationEvidence() []string {
	return []string{
		"each value adds the frequency it has already accumulated before that frequency is " +
			"incremented, so every unordered pair of equal values contributes exactly one to the " +
			"count and duplicates are included",
		"the traversal reads the input and writes only the fresh table, so the input is never " +
			"changed and a nil or empty input returns the zero count",
	}
}
