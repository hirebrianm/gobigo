package analysis

import (
	"go/ast"
	"go/types"
	"strings"
)

// Require the predeclared types string and rune in separate parameter fields.
func (a *analyzer) runeSearchParameters(declaration *ast.FuncDecl) (*types.Var, *types.Var, bool) {
	fields := declaration.Type.Params.List
	if len(fields) != 2 || !a.isPredeclared(fields[0].Type, types.Typ[types.String]) ||
		!a.isPlainRune(fields[1].Type) {
		return nil, nil, false
	}
	text, ok := a.searchParameter(fields[0])
	if !ok {
		return nil, nil, false
	}
	key, ok := a.searchParameter(fields[1])
	if !ok || key == text {
		return nil, nil, false
	}
	return text, key, true
}

// The spelling alone would also accept a local alias called rune.
func (a *analyzer) isPlainRune(expr ast.Expr) bool {
	ident, ok := expr.(*ast.Ident)
	if !ok || ident.Name != "rune" {
		return false
	}
	return a.evidence.object(ident) == types.Universe.Lookup("rune")
}

func runeSearchCases(text *types.Var, symbol string) SearchCases {
	return searchCasesPair(SearchRuneRange, runeSearchDimension(text, symbol),
		SearchCase{Evidence: runeSearchBestEvidence(), Reason: searchBestReason()},
		SearchCase{Growth: GrowthLinear, Expression: linearExpression(symbol),
			Evidence: runeSearchWorstEvidence(symbol), Reason: runeSearchWorstReason()})
}

func runeSearchDimension(text *types.Var, symbol string) Dimension {
	name := text.Name()
	return Dimension{Name: name, Symbol: symbol, Definition: symbol + " = len(" + name + ") in bytes"}
}

func runeSearchBestEvidence() []string {
	return []string{
		"range reads the string descriptor once, even for an empty string",
		"a match at the first rune ends the scan after one comparison",
	}
}

func runeSearchWorstEvidence(symbol string) []string {
	return []string{
		"the range index is a byte offset into the string",
		"each step decodes one to four bytes, consuming one byte for invalid UTF-8",
		"a nonempty string needs 1 to " + symbol + " comparisons because an early match can stop the scan",
		"an absent key or a first match at the final rune requires a full scan",
		"a full scan of " + symbol + " bytes takes between ceil(" + symbol + "/4) and " + symbol + " constant-time steps",
	}
}

func runeSearchWorstReason() string {
	return "the last rune or a miss can require scanning all bytes"
}

// Validate the byte unit before applying the shared length checks.
func validateRuneDimension(dimension Dimension) bool {
	const suffix = " in bytes"
	if !strings.HasSuffix(dimension.Definition, suffix) {
		return false
	}
	// Remove the suffix and check the base dimension.
	base := strings.TrimSuffix(dimension.Definition, suffix)
	baseDim := Dimension{Name: dimension.Name, Symbol: dimension.Symbol, Definition: base}
	return plausibleDimension(baseDim)
}
