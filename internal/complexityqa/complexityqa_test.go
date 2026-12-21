package complexityqa_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/complexityqa"
)

// constant is the bound the analyzer reports for a supported constant-time
// declaration: a tight bound of the constant growth class, an expression of exactly
// "1", established, with the rule that produced it named. Every case that expects a
// pass starts from it.
func constant() analysis.Bound {
	return analysis.Bound{
		Kind:       analysis.Theta,
		Expression: "1",
		Growth:     analysis.GrowthConstant,
		Certainty:  analysis.CertaintyEstablished,
		Evidence:   []string{"every statement in the body is a supported constant-time operation"},
	}
}

// linear is the bound the analyzer reports for a declaration whose one proved range
// loop makes its inclusive cost linear: a tight bound of the linear growth class, an
// expression of "1 + n", the size it grows in carried on the bound's own dimension,
// established, with the rules that produced it named.
func linear() analysis.Bound {
	return analysis.Bound{
		Kind:       analysis.Theta,
		Expression: "1 + n",
		Growth:     analysis.GrowthLinear,
		Dimension: analysis.Dimension{
			Name:       "values",
			Symbol:     "n",
			Definition: "n = len(values)",
		},
		Certainty: analysis.CertaintyEstablished,
		Evidence:  []string{"the body holds exactly one range loop and the rules proved it linear"},
	}
}

// logarithmic is the bound the analyzer reports for a declaration whose one proved
// halving loop makes its inclusive cost logarithmic: a tight bound of the logarithmic
// growth class, an expression of "1 + log₂ N", the value that size is clamped to
// carried on the bound's own dimension, established, with the rules that produced it
// named.
func logarithmic() analysis.Bound {
	return analysis.Bound{
		Kind:       analysis.Theta,
		Expression: "1 + log₂ N",
		Growth:     analysis.GrowthLogarithmic,
		Dimension: analysis.Dimension{
			Name:       "n",
			Symbol:     "N",
			Definition: "N = max(1, n)",
		},
		Certainty: analysis.CertaintyEstablished,
		Evidence:  []string{"the body holds exactly one loop and the rules proved that loop's inclusive cost logarithmic"},
	}
}

func signedRecursion() analysis.Bound {
	return analysis.Bound{
		Kind:       analysis.Theta,
		Expression: "1 + log₂ N",
		Growth:     analysis.GrowthLogarithmic,
		Dimension: analysis.Dimension{
			Name:       "n",
			Symbol:     "N",
			Definition: "N = 1 + abs(n)",
		},
		Certainty: analysis.CertaintyEstablished,
		Evidence:  []string{"the magnitudes reach zero in ⌈log₂ N⌉ halvings"},
	}
}

func nested() analysis.Bound {
	return analysis.Bound{
		Kind:       analysis.Theta,
		Expression: "1 + n·(m + 1)",
		Growth:     analysis.GrowthNestedRanges,
		Dimension: analysis.Dimension{
			Name: "xs", Symbol: "n", Definition: "n = len(xs)",
		},
		InnerDimension: analysis.Dimension{
			Name: "ys", Symbol: "m", Definition: "m = len(ys)",
		},
		Certainty: analysis.CertaintyEstablished,
		Evidence:  []string{"the body holds exactly one pair of nested slice ranges and the rules proved it"},
	}
}

func sequential() analysis.Bound {
	return analysis.Bound{
		Kind:       analysis.Theta,
		Expression: "1 + n + m",
		Growth:     analysis.GrowthSequentialRanges,
		Dimension: analysis.Dimension{
			Name: "xs", Symbol: "n", Definition: "n = len(xs)",
		},
		InnerDimension: analysis.Dimension{
			Name: "ys", Symbol: "m", Definition: "m = len(ys)",
		},
		Certainty: analysis.CertaintyEstablished,
		Evidence:  []string{"the body holds exactly two complete range traversals and the rules summed them"},
	}
}

const byteScanPrecondition = "materializing the result costs time proportional to its byte length"

// sequentialBytes describes a conditional sum over two string inputs.
func sequentialBytes() analysis.Bound {
	return analysis.Bound{
		Kind:       analysis.Theta,
		Expression: "1 + n + m",
		Growth:     analysis.GrowthSequentialRanges,
		Dimension: analysis.Dimension{
			Name: "text", Symbol: "n", Definition: "n = len(text) in bytes",
		},
		InnerDimension: analysis.Dimension{
			Name: "data", Symbol: "m", Definition: "m = len(data) in bytes",
		},
		Certainty:   analysis.CertaintyConditional,
		Assumptions: []string{byteScanPrecondition},
		Evidence:    []string{"the body scans both strings once in sequence and the rules summed them"},
	}
}

const triangularPrecondition = "the predeclared len is not shadowed by a declaration in another file of the " +
	"same package, which this analysis cannot read"

func triangular() analysis.Bound {
	return analysis.Bound{
		Kind:       analysis.Theta,
		Expression: "1 + n²",
		Growth:     analysis.GrowthTriangular,
		Dimension: analysis.Dimension{
			Name: "values", Symbol: "n", Definition: "n = len(values)",
		},
		Certainty:   analysis.CertaintyConditional,
		Assumptions: []string{triangularPrecondition},
		Evidence:    []string{"the body holds exactly one pair of dependent indexed loops and the rules proved its inclusive cost"},
	}
}

func conditional() analysis.Bound {
	bound := constant()
	bound.Certainty = analysis.CertaintyConditional
	bound.Assumptions = []string{"the predeclared name is not shadowed"}
	return bound
}

func inconsistent() analysis.Bound {
	bound := constant()
	bound.Assumptions = []string{"the predeclared name is not shadowed"}
	return bound
}

func unknown() analysis.Bound {
	return analysis.Bound{}
}

func selected() complexityqa.Budget {
	return complexityqa.Budget{Kind: complexityqa.BudgetConstantTime}
}

func TestConstantBudgetAcceptsAnEstablishedConstant(t *testing.T) {
	fact := complexityqa.FactOf(complexityqa.Declaration{
		Name:  "Answer",
		Bound: constant(),
	})
	if !fact.Supported() || fact.Growth != complexityqa.GrowthConstant {
		t.Fatalf("a supported constant bound was not read as the constant class: %+v", fact)
	}
	if verdict := complexityqa.Compare(selected(), fact); verdict != complexityqa.VerdictWithin {
		t.Errorf("verdict = %v, want %v", verdict, complexityqa.VerdictWithin)
	}
}

func TestLinearBudgetIsAProvenExceedance(t *testing.T) {
	fact := complexityqa.FactOf(complexityqa.Declaration{Name: "Sum", Bound: linear()})
	if !fact.Supported() || fact.Growth != complexityqa.GrowthLinear {
		t.Fatalf("an established linear bound was not read as the linear class: %+v", fact)
	}
	if !fact.Established {
		t.Errorf("an established linear bound was not read as established: %+v", fact)
	}
	if fact.Dimension.Definition != "n = len(values)" || fact.Dimension.Symbol != "n" {
		t.Errorf("the fact did not carry the bound's own dimension: %+v", fact.Dimension)
	}
	if verdict := complexityqa.Compare(selected(), fact); verdict != complexityqa.VerdictOver {
		t.Errorf("verdict = %v, want %v", verdict, complexityqa.VerdictOver)
	}
}

func TestLogarithmicBudgetIsAProvenExceedance(t *testing.T) {
	renamed := logarithmic()
	renamed.Dimension = analysis.Dimension{
		Name: "N", Symbol: "M", Definition: "M = max(1, N)",
	}
	renamed.Expression = "1 + log₂ M"

	for name, bound := range map[string]analysis.Bound{"a size stated in N": logarithmic(), "a size stated in M": renamed} {
		fact := complexityqa.FactOf(complexityqa.Declaration{Name: "Halve", Bound: bound})
		if !fact.Supported() || fact.Growth != complexityqa.GrowthLogarithmic {
			t.Errorf("%s: bound %+v yielded %+v, want the logarithmic class", name, bound, fact)
		}
		if !fact.Established {
			t.Errorf("%s: an established logarithmic bound was not read as established: %+v", name, fact)
		}
		if fact.Dimension != bound.Dimension {
			t.Errorf("%s: the fact carried %+v, want %+v", name, fact.Dimension, bound.Dimension)
		}
		if verdict := complexityqa.Compare(selected(), fact); verdict != complexityqa.VerdictOver {
			t.Errorf("%s: verdict = %v, want %v", name, verdict, complexityqa.VerdictOver)
		}
	}
}

func TestSignedRecursionBudgetIsAProvenExceedance(t *testing.T) {
	renamed := signedRecursion()
	renamed.Dimension = analysis.Dimension{
		Name: "N", Symbol: "M", Definition: "M = 1 + abs(N)",
	}
	renamed.Expression = "1 + log₂ M"

	for name, bound := range map[string]analysis.Bound{
		"a size stated in N": signedRecursion(), "a size stated in M": renamed,
	} {
		fact := complexityqa.FactOf(complexityqa.Declaration{Name: "Bits", Bound: bound})
		if !fact.Supported() || fact.Growth != complexityqa.GrowthLogarithmic {
			t.Errorf("%s: bound %+v yielded %+v, want the logarithmic class", name, bound, fact)
		}
		if !fact.Established {
			t.Errorf("%s: an established logarithmic bound was not read as established: %+v", name, fact)
		}
		if fact.Dimension != bound.Dimension {
			t.Errorf("%s: the fact carried %+v, want %+v", name, fact.Dimension, bound.Dimension)
		}
		if verdict := complexityqa.Compare(selected(), fact); verdict != complexityqa.VerdictOver {
			t.Errorf("%s: verdict = %v, want %v", name, verdict, complexityqa.VerdictOver)
		}
	}
}

func TestSignedRecursionFactsFailClosed(t *testing.T) {
	redefined := signedRecursion()
	redefined.Dimension.Definition = "N = n"
	clampedSize := signedRecursion()
	clampedSize.Dimension.Definition = "N = max(1, n)"
	lengthSize := signedRecursion()
	lengthSize.Dimension.Definition = "N = len(n)"
	numericSymbol := signedRecursion()
	numericSymbol.Dimension.Symbol = "0"
	numericSymbol.Expression = "1 + log₂ 0"
	definesANumber := signedRecursion()
	definesANumber.Dimension.Definition = "0 = 1 + abs(n)"
	blankIdentifier := signedRecursion()
	blankIdentifier.Dimension.Name = "_"
	keywordIdentifier := signedRecursion()
	keywordIdentifier.Dimension.Name = "for"
	contradictory := signedRecursion()
	contradictory.Expression = "1"
	unproved := signedRecursion()
	unproved.Certainty = analysis.CertaintyUnknown
	conditional := signedRecursion()
	conditional.Certainty = analysis.CertaintyConditional
	conditional.Assumptions = []string{"the predeclared name is not shadowed"}
	unevidenced := signedRecursion()
	unevidenced.Evidence = nil

	cases := map[string]analysis.Bound{
		"a size defined by the bare parameter": redefined,
		"a size defined over a slice length":   lengthSize,
		"a symbol that is not an identifier":   numericSymbol,
		"a definition that defines a number":   definesANumber,
		"a parameter that is the blank":        blankIdentifier,
		"a parameter that is a keyword":        keywordIdentifier,
		"a class stating the constant":         contradictory,
		"a bound of unknown certainty":         unproved,
		"a conditional bound":                  conditional,
		"a bound with no evidence":             unevidenced,
	}
	for name, bound := range cases {
		t.Run(name, func(t *testing.T) {
			fact := complexityqa.FactOf(complexityqa.Declaration{Name: "Bits", Bound: bound})
			if fact.Supported() {
				t.Errorf("bound %+v yielded a supported fact %+v", bound, fact)
			}
			if verdict := complexityqa.Compare(selected(), fact); verdict != complexityqa.VerdictInconclusive {
				t.Errorf("verdict = %v, want %v", verdict, complexityqa.VerdictInconclusive)
			}
		})
	}

	// The clamped size stays a size of its own: it is admitted, but as the clamped
	// logarithmic size and not as the signed one, so the two cannot be exchanged.
	clamped := complexityqa.FactOf(complexityqa.Declaration{Name: "Depth", Bound: clampedSize})
	if !clamped.Supported() || clamped.Dimension != logarithmic().Dimension {
		t.Errorf("the clamped size was not read as its own: %+v", clamped)
	}
	signed := complexityqa.FactOf(complexityqa.Declaration{Name: "Bits", Bound: signedRecursion()})
	if signed.Dimension == clamped.Dimension {
		t.Errorf("both sizes read as one: %+v", signed.Dimension)
	}
}

// TestLogarithmicFactsFailClosed covers every way a logarithmic bound can fail to be a
// fact. Each yields no growth class at all, so none is ever an exceedance: a
// fabricated expression, a class that disagrees with the expression or the dimension
// beside it, a dimension defined by anything other than the parameter's clamped entry
// value, a missing rule, a conditional bound, and an assumption are each a claim
// nobody can check.
func TestLogarithmicFactsFailClosed(t *testing.T) {
	noDimension := logarithmic()
	noDimension.Dimension = analysis.Dimension{}
	linearDimension := logarithmic()
	linearDimension.Dimension = linear().Dimension
	linearDimension.Expression = "1 + log₂ n"
	lengthDefinition := logarithmic()
	lengthDefinition.Dimension.Definition = "N = len(n)"
	ownNameIsSymbol := logarithmic()
	ownNameIsSymbol.Dimension.Name = "N"
	ownNameIsSymbol.Dimension.Definition = "N = max(1, N)"
	numericSymbol := logarithmic()
	numericSymbol.Dimension.Symbol = "0"
	numericSymbol.Expression = "1 + log₂ 0"
	definesANumber := logarithmic()
	definesANumber.Dimension.Definition = "0 = max(1, n)"
	blankIdentifier := logarithmic()
	blankIdentifier.Dimension.Name = "_"
	contradictory := logarithmic()
	contradictory.Expression = "1"
	unproved := logarithmic()
	unproved.Certainty = analysis.CertaintyUnknown
	conditional := logarithmic()
	conditional.Certainty = analysis.CertaintyConditional
	conditional.Assumptions = []string{"the predeclared name is not shadowed"}
	unevidenced := logarithmic()
	unevidenced.Evidence = nil
	fabricated := logarithmic()
	fabricated.Growth = analysis.GrowthNone

	cases := map[string]analysis.Bound{
		"a logarithmic class with no dimension":           noDimension,
		"a logarithmic class carrying a length dimension": linearDimension,
		"a logarithmic definition over a slice length":    lengthDefinition,
		"a parameter that owns the symbol, stated in it":  ownNameIsSymbol,
		"a symbol that is not an identifier":              numericSymbol,
		"a definition that defines a number":              definesANumber,
		"a class whose parameter is the blank identifier": blankIdentifier,
		"a logarithmic class stating the constant":        contradictory,
		"a logarithmic bound of unknown certainty":        unproved,
		"a conditional logarithmic bound":                 conditional,
		"a logarithmic bound with no evidence":            unevidenced,
		"a logarithmic expression with no growth class":   fabricated,
	}
	for name, bound := range cases {
		t.Run(name, func(t *testing.T) {
			fact := complexityqa.FactOf(complexityqa.Declaration{Name: "Halve", Bound: bound})
			if fact.Supported() {
				t.Errorf("bound %+v yielded a supported fact %+v", bound, fact)
			}
			if verdict := complexityqa.Compare(selected(), fact); verdict != complexityqa.VerdictInconclusive {
				t.Errorf("verdict = %v, want %v", verdict, complexityqa.VerdictInconclusive)
			}
		})
	}
}

// TestLinearFactsFailClosed covers every way a growing bound can fail to be a fact.
// Each of them must yield no growth class at all, so none is ever an exceedance: a
// fabricated expression, a class that disagrees with the expression or the dimension
// beside it, a missing dimension, a missing rule, a conditional bound, and a bound
// that rests on an assumption are each a claim nobody can check.
func TestLinearFactsFailClosed(t *testing.T) {
	noDimension := linear()
	noDimension.Dimension = analysis.Dimension{}
	emptySymbol := linear()
	emptySymbol.Dimension.Symbol = "   "
	fabricated := analysis.Bound{
		Kind:       analysis.Theta,
		Expression: "1 + n",
		Certainty:  analysis.CertaintyEstablished,
		Evidence:   []string{"a rule"},
	}
	stringOnly := analysis.Bound{
		Kind:       analysis.Theta,
		Expression: "n",
		Growth:     analysis.GrowthLinear,
		Dimension: analysis.Dimension{
			Name: "values", Symbol: "n", Definition: "n = len(values)",
		},
		Certainty: analysis.CertaintyEstablished,
		Evidence:  []string{"a rule"},
	}
	contradictory := linear()
	contradictory.Expression = "1"
	unproved := linear()
	unproved.Certainty = analysis.CertaintyUnknown
	conditional := linear()
	conditional.Certainty = analysis.CertaintyConditional
	conditional.Assumptions = []string{"the predeclared name is not shadowed"}
	inconsistent := linear()
	inconsistent.Assumptions = []string{"the predeclared name is not shadowed"}
	unevidenced := linear()
	unevidenced.Evidence = nil
	blankEvidence := linear()
	blankEvidence.Evidence = []string{"  "}
	noName := linear()
	noName.Dimension.Name = ""
	blankName := linear()
	blankName.Dimension.Name = "  "
	blankIdentifier := linear()
	blankIdentifier.Dimension.Name = "_"
	noDefinition := linear()
	noDefinition.Dimension.Definition = ""
	definedElsewhere := linear()
	definedElsewhere.Dimension.Name = "rows"
	definitionElsewhere := linear()
	definitionElsewhere.Dimension.Definition = "k = len(xs)"
	ownNameIsSymbol := linear()
	ownNameIsSymbol.Dimension.Name = "n"
	ownNameIsSymbol.Dimension.Definition = "n = len(n)"
	numericSymbol := linear()
	numericSymbol.Dimension.Symbol = "0"
	numericSymbol.Expression = "1 + 0"
	definesANumber := linear()
	definesANumber.Dimension.Definition = "0 = len(values)"

	cases := map[string]analysis.Bound{
		"a linear class with no dimension":               noDimension,
		"a linear class whose symbol is blank":           emptySymbol,
		"a linear expression with no growth class":       fabricated,
		"a linear growth class and a plain symbol":       stringOnly,
		"a linear class stating the constant":            contradictory,
		"a linear bound of unknown certainty":            unproved,
		"a conditional linear bound":                     conditional,
		"an established linear bound with an assumption": inconsistent,
		"a linear bound with no evidence":                unevidenced,
		"a linear bound whose only evidence is blank":    blankEvidence,
		"a linear class with no parameter name":          noName,
		"a linear class whose parameter name is blank":   blankName,
		"a linear class whose parameter is the blank":    blankIdentifier,
		"a linear class with no definition":              noDefinition,
		"a definition that names another parameter":      definedElsewhere,
		"a definition of another symbol over another":    definitionElsewhere,
		"a parameter named n stated in n":                ownNameIsSymbol,
		"a symbol that is not an identifier":             numericSymbol,
		"a definition that defines a number":             definesANumber,
	}
	for name, bound := range cases {
		t.Run(name, func(t *testing.T) {
			fact := complexityqa.FactOf(complexityqa.Declaration{Name: "Sum", Bound: bound})
			if fact.Supported() {
				t.Errorf("bound %+v yielded a supported fact %+v", bound, fact)
			}
			if verdict := complexityqa.Compare(selected(), fact); verdict != complexityqa.VerdictInconclusive {
				t.Errorf("verdict = %v, want %v", verdict, complexityqa.VerdictInconclusive)
			}
		})
	}
}

// TestBothApprovedSymbolsAreAdmitted covers the two sizes a growing bound may
// legitimately state, and the ordinary constant beside them.
//
// Reasoning: the guard has to admit what the analyzer actually produces rather than
// only refuse bad fields, and the analyzer states a growth in n unless the ranged
// parameter is itself named n, in which case it states m. Both forms carry a real
// parameter, the approved symbol for it, and a definition built from exactly those
// two, so both are proven exceedances; an ordinary constant is still a fit, so the
// guard is not a blanket refusal of every bound that carries or lacks a dimension.
func TestBothApprovedSymbolsAreAdmitted(t *testing.T) {
	renamed := analysis.Bound{
		Kind:       analysis.Theta,
		Expression: "1 + m",
		Growth:     analysis.GrowthLinear,
		Dimension: analysis.Dimension{
			Name: "n", Symbol: "m", Definition: "m = len(n)",
		},
		Certainty: analysis.CertaintyEstablished,
		Evidence:  []string{"the body holds exactly one range loop and the rules proved it linear"},
	}
	for name, bound := range map[string]analysis.Bound{"a size stated in n": linear(), "a size stated in m": renamed} {
		fact := complexityqa.FactOf(complexityqa.Declaration{Name: "Sum", Bound: bound})
		if !fact.Supported() || fact.Growth != complexityqa.GrowthLinear {
			t.Errorf("%s: bound %+v yielded %+v, want the linear class", name, bound, fact)
		}
		if fact.Dimension != bound.Dimension {
			t.Errorf("%s: the fact carried %+v, want %+v", name, fact.Dimension, bound.Dimension)
		}
		if verdict := complexityqa.Compare(selected(), fact); verdict != complexityqa.VerdictOver {
			t.Errorf("%s: verdict = %v, want %v", name, verdict, complexityqa.VerdictOver)
		}
	}
	constantFact := complexityqa.FactOf(complexityqa.Declaration{Name: "Answer", Bound: constant()})
	if !constantFact.Supported() || constantFact.Growth != complexityqa.GrowthConstant {
		t.Errorf("an ordinary constant bound yielded %+v", constantFact)
	}
	if verdict := complexityqa.Compare(selected(), constantFact); verdict != complexityqa.VerdictWithin {
		t.Errorf("verdict = %v, want %v", verdict, complexityqa.VerdictWithin)
	}
}

func integerValue() analysis.Bound {
	bound := linear()
	bound.Expression = "1 + N"
	bound.Dimension = analysis.Dimension{
		Name: "n", Symbol: "N", Definition: "N = max(0, n)",
	}
	return bound
}

// Linear time accepts exactly the nonnegative value bound or an existing
// length dimension. The positive clamp belongs to logarithmic time.
func TestIntegerValueSizesAreAdmitted(t *testing.T) {
	ownNameIsSymbol := integerValue()
	ownNameIsSymbol.Expression = "1 + M"
	ownNameIsSymbol.Dimension = analysis.Dimension{
		Name: "N", Symbol: "M", Definition: "M = max(0, N)",
	}
	renamed := integerValue()
	renamed.Dimension = analysis.Dimension{
		Name: "count", Symbol: "N", Definition: "N = max(0, count)",
	}

	for name, bound := range map[string]analysis.Bound{
		"a size stated in N":                        integerValue(),
		"a parameter that owns the symbol":          ownNameIsSymbol,
		"a size stated in another parameter's name": renamed,
	} {
		fact := complexityqa.FactOf(complexityqa.Declaration{Name: "Count", Bound: bound})
		if !fact.Supported() || fact.Growth != complexityqa.GrowthLinear {
			t.Errorf("%s: bound %+v yielded %+v, want the linear class", name, bound, fact)
		}
		if fact.Dimension != bound.Dimension {
			t.Errorf("%s: the fact carried %+v, want %+v", name, fact.Dimension, bound.Dimension)
		}
		if verdict := complexityqa.Compare(selected(), fact); verdict != complexityqa.VerdictOver {
			t.Errorf("%s: verdict = %v, want %v", name, verdict, complexityqa.VerdictOver)
		}
	}

	clampedAtOne := integerValue()
	clampedAtOne.Dimension.Definition = "N = max(1, n)"
	lengthDefinition := integerValue()
	lengthDefinition.Dimension.Definition = "N = len(n)"
	lengthSymbol := linear()
	lengthSymbol.Dimension.Symbol = "N"
	wrongSymbol := integerValue()
	wrongSymbol.Expression = "1 + M"
	wrongSymbol.Dimension.Symbol = "M"
	wrongSymbol.Dimension.Definition = "M = max(0, n)"
	blankName := integerValue()
	blankName.Dimension.Name = "_"
	blankName.Dimension.Definition = "N = max(0, _)"
	badName := integerValue()
	badName.Dimension.Name = "count-1"
	badName.Dimension.Definition = "N = max(0, count-1)"
	wrongExpression := integerValue()
	wrongExpression.Expression = "1 + M"
	shadow := integerValue()
	shadow.Dimension.Name = "N"
	shadow.Dimension.Definition = "N = max(0, N)"
	definesANumber := integerValue()
	definesANumber.Dimension.Definition = "0 = max(0, n)"
	noDimension := integerValue()
	noDimension.Dimension = analysis.Dimension{}

	for name, bound := range map[string]analysis.Bound{
		"invalid identifier":                 badName,
		"wrong expression":                   wrongExpression,
		"symbol hiding its parameter":        shadow,
		"a value size clamped at one":        clampedAtOne,
		"a value symbol defined by a length": lengthDefinition,
		"a length symbol stated in N":        lengthSymbol,
		"a symbol that is not the one taken": wrongSymbol,
		"a parameter that is the blank":      blankName,
		"a definition that defines a number": definesANumber,
		"a value class with no dimension":    noDimension,
	} {
		fact := complexityqa.FactOf(complexityqa.Declaration{Name: "Count", Bound: bound})
		if fact.Supported() {
			t.Errorf("%s: bound %+v yielded a supported fact %+v", name, bound, fact)
		}
		if verdict := complexityqa.Compare(selected(), fact); verdict != complexityqa.VerdictInconclusive {
			t.Errorf("%s: verdict = %v, want %v", name, verdict, complexityqa.VerdictInconclusive)
		}
	}
}

// byteCount is the bound the analyzer reports for a plain rune count over one string
// parameter: a linear bound whose size is the parameter's byte length, stated in the
// one special form that rule produces, with the "in bytes" suffix that keeps the byte
// length distinct from the rune count the loop performs.
func byteCount(name, symbol string) analysis.Bound {
	return analysis.Bound{
		Kind:       analysis.Theta,
		Expression: "1 + " + symbol,
		Growth:     analysis.GrowthLinear,
		Dimension: analysis.Dimension{
			Name:       name,
			Symbol:     symbol,
			Definition: symbol + " = len(" + name + ") in bytes",
		},
		Certainty: analysis.CertaintyEstablished,
		Evidence:  []string{"the body holds exactly one range loop over the string parameter"},
	}
}

// A counter can occupy the first symbol. Only the byte form allows the second.
func TestByteLengthSizesAreAdmitted(t *testing.T) {
	for _, pair := range [][2]string{
		{"s", "n"}, {"s", "m"},
		{"n", "m"}, {"n", "k"},
		{"m", "n"}, {"m", "k"},
	} {
		bound := byteCount(pair[0], pair[1])
		fact := complexityqa.FactOf(complexityqa.Declaration{Name: "Count", Bound: bound})
		if !fact.Supported() || fact.Growth != complexityqa.GrowthLinear {
			t.Errorf("%s over %s: bound %+v yielded %+v, want the linear class",
				pair[1], pair[0], bound, fact)
		}
		if fact.Dimension != bound.Dimension {
			t.Errorf("%s over %s: the fact carried %+v, want %+v",
				pair[1], pair[0], fact.Dimension, bound.Dimension)
		}
		if verdict := complexityqa.Compare(selected(), fact); verdict != complexityqa.VerdictOver {
			t.Errorf("%s over %s: verdict = %v, want %v", pair[1], pair[0], verdict, complexityqa.VerdictOver)
		}
	}

	missingSuffix := byteCount("s", "m")
	missingSuffix.Dimension.Definition = "m = len(s)"
	thirdSymbol := byteCount("s", "k")
	parameterOwnsSymbol := byteCount("n", "n")
	symbolIsParameter := byteCount("s", "s")
	blankName := byteCount("s", "m")
	blankName.Dimension.Name = "_"
	blankName.Dimension.Definition = "m = len(_) in bytes"
	badName := byteCount("s", "m")
	badName.Dimension.Name = "count-1"
	badName.Dimension.Definition = "m = len(count-1) in bytes"
	wrongExpression := byteCount("s", "m")
	wrongExpression.Expression = "1 + n"

	for name, bound := range map[string]analysis.Bound{
		"a missing in bytes suffix":              missingSuffix,
		"the third symbol":                       thirdSymbol,
		"a symbol the parameter owns":            parameterOwnsSymbol,
		"a symbol that is the parameter":         symbolIsParameter,
		"a parameter that is the blank":          blankName,
		"a parameter that is not an identifier":  badName,
		"an expression that states another size": wrongExpression,
	} {
		fact := complexityqa.FactOf(complexityqa.Declaration{Name: "Count", Bound: bound})
		if fact.Supported() {
			t.Errorf("%s: bound %+v yielded a supported fact %+v", name, bound, fact)
		}
		if verdict := complexityqa.Compare(selected(), fact); verdict != complexityqa.VerdictInconclusive {
			t.Errorf("%s: verdict = %v, want %v", name, verdict, complexityqa.VerdictInconclusive)
		}
	}
}

// TestNestedRangesAreComparedAsPolynomial covers the one growth class the analyzer
// reaches with two input sizes.
//
// Reasoning: the class this comparator's order puts a two-size bound in is Polynomial, so
// that is what the fact carries and that is what decides the verdict. The comparison is
// the only thing that reads it that way: both dimensions travel on the fact unchanged, so
// a report still renders the two sizes the bound states. The refusals are the ones that
// would make the claim something other than what was proved — one size stated twice, one
// parameter stated twice, a symbol that is not the one the shared selection picks for those
// two parameter names, a name or definition that does not match its own field, a missing
// size, and an expression in the wrong order.
func TestNestedRangesAreComparedAsPolynomial(t *testing.T) {
	renamed := nested()
	renamed.Expression = "1 + p·(q + 1)"
	renamed.Dimension = analysis.Dimension{Name: "n", Symbol: "p", Definition: "p = len(n)"}
	renamed.InnerDimension = analysis.Dimension{Name: "m", Symbol: "q", Definition: "q = len(m)"}

	swapped := nested()
	swapped.Expression = "1 + m·(n + 1)"
	swapped.Dimension = analysis.Dimension{Name: "ys", Symbol: "m", Definition: "m = len(ys)"}
	swapped.InnerDimension = analysis.Dimension{Name: "xs", Symbol: "n", Definition: "n = len(xs)"}

	oneSymbol := nested()
	oneSymbol.Expression = "1 + n·(n + 1)"
	oneSymbol.InnerDimension = analysis.Dimension{Name: "xs", Symbol: "n", Definition: "n = len(xs)"}

	wrongSymbol := nested()
	wrongSymbol.Expression = "1 + m·(n + 1)"
	wrongSymbol.InnerDimension = analysis.Dimension{Name: "ys", Symbol: "m", Definition: "m = len(ys)"}

	noInner := nested()
	noInner.InnerDimension = analysis.Dimension{}

	wrongOrder := nested()
	wrongOrder.Expression = "1 + n + m"

	bodyCount := nested()
	bodyCount.Expression = "1 + n·m"

	innerNameIsOuterSymbol := nested()
	innerNameIsOuterSymbol.InnerDimension = analysis.Dimension{Name: "n", Symbol: "m", Definition: "m = len(n)"}

	innerDefinitionElsewhere := nested()
	innerDefinitionElsewhere.InnerDimension.Definition = "m = len(xs)"

	unestablished := nested()
	unestablished.Certainty = analysis.CertaintyConditional

	unevidenced := nested()
	unevidenced.Evidence = nil

	admitted := map[string]analysis.Bound{"the canonical pair": nested(), "a pair stated in p and q": renamed}
	for name, bound := range admitted {
		fact := complexityqa.FactOf(complexityqa.Declaration{Name: "Pairs", Bound: bound})
		if !fact.Supported() || fact.Growth != complexityqa.GrowthPolynomial {
			t.Errorf("%s: bound %+v yielded %+v, want the polynomial class", name, bound, fact)
		}
		if fact.Dimension != bound.Dimension || fact.InnerDimension != bound.InnerDimension {
			t.Errorf("%s: the fact carried %q and %q, want %q and %q", name,
				fact.Dimension, fact.InnerDimension, bound.Dimension, bound.InnerDimension)
		}
		if verdict := complexityqa.Compare(selected(), fact); verdict != complexityqa.VerdictOver {
			t.Errorf("%s: verdict = %v, want %v", name, verdict, complexityqa.VerdictOver)
		}
	}

	innerNameIsSymbol := nested()
	innerNameIsSymbol.InnerDimension = analysis.Dimension{Name: "m", Symbol: "m", Definition: "m = len(m)"}

	blankInnerName := nested()
	blankInnerName.InnerDimension.Name = "_"

	// One parameter under two labels: two different symbols and two well-formed
	// definitions, but no second size.
	sameParameter := nested()
	sameParameter.InnerDimension = analysis.Dimension{Name: "xs", Symbol: "m", Definition: "m = len(xs)"}

	refused := map[string]analysis.Bound{
		"an inner dimension on a linear class":      withInner(linear()),
		"an inner dimension on a constant class":    withInner(constant()),
		"an inner dimension on a logarithmic class": withInner(logarithmic()),
		"two symbols for one letter":                oneSymbol,
		"a symbol the shared selection rejects":     wrongSymbol,
		"a name that is not a Go identifier":        numericInnerName,
		"a name that is the blank identifier":       blankInnerName,
		"a missing inner size":                      noInner,
		"an expression in the wrong order":          wrongOrder,
		"the body count instead of the bound":       bodyCount,
		"a name that is the other symbol":           innerNameIsOuterSymbol,
		"a definition of another parameter":         innerDefinitionElsewhere,
		"a conditional nested bound":                unestablished,
		"a nested bound with no evidence":           unevidenced,
		"a pair whose parameters own both symbols":  ownedSymbols,
		"the halves stated in the other order":      swapped,
		"a symbol the inner name owns":              innerNameIsSymbol,
		"both sizes over one parameter":             sameParameter,
	}
	for name, bound := range refused {
		fact := complexityqa.FactOf(complexityqa.Declaration{Name: "Pairs", Bound: bound})
		if fact.Supported() {
			t.Errorf("%s: bound %+v yielded a supported fact %+v", name, bound, fact)
		}
		if verdict := complexityqa.Compare(selected(), fact); verdict != complexityqa.VerdictInconclusive {
			t.Errorf("%s: verdict = %v, want %v", name, verdict, complexityqa.VerdictInconclusive)
		}
	}
}

// withInner returns the given bound carrying an inner size no class of it has.
func withInner(bound analysis.Bound) analysis.Bound {
	bound.InnerDimension = analysis.Dimension{Name: "ys", Symbol: "m", Definition: "m = len(ys)"}
	return bound
}

// The nested bounds whose fields disagree with each other.
var (
	// numericInnerName states a size over a name that is not a Go identifier.
	numericInnerName = withName(nested(), "0", "m", "m = len(0)")
	// ownedSymbols is over parameters named n and m, whose first two free symbols are
	// p and q, so stating m for the second is not the selection.
	ownedSymbols = func() analysis.Bound {
		bound := withName(nested(), "n", "m", "m = len(m)")
		bound.Expression = "1 + n·(m + 1)"
		return bound
	}()
)

// withName returns the pair bound with one of its two sizes replaced.
func withName(bound analysis.Bound, name, symbol, definition string) analysis.Bound {
	bound.InnerDimension = analysis.Dimension{Name: name, Symbol: symbol, Definition: definition}
	return bound
}

// TestSequentialRangesAreComparedAsLinear covers the additive two-size class beside
// the nested product.
//
// Reasoning: the sum of two complete traversals grows in the two lengths added, which
// is the class this comparator's order puts a bound of that shape in, Linear, so that
// is what the fact carries and what decides the verdict. Both sizes still travel on
// the fact unchanged, so a report renders the two lengths the bound states rather
// than one of them, and the sum is not read as the product of the same two sizes.
// The refusals are the ones that would make the claim something other than what was
// proved: a product or a single size stated over the same pair, the halves in the
// other order, one parameter under two labels, a symbol the shared selection does not
// pick, a definition of another parameter, a name that is not an identifier, a missing
// size, a conditional bound, an established bound still resting on an assumption, and
// no evidence at all.
//
// The same additive sum also admits two conditional byte lengths, the pair the string
// rule states: the fact keeps the linear class and both sizes but is never established,
// because the assumptions leave the verdict inconclusive against every budget. Over
// that pair an established claim, a missing or blank assumption, a slice length beside
// a byte length, a rejected symbol, a product, duplicate names and the same blank,
// missing and unevidenced shapes as above are refused as well.
func TestSequentialRangesAreComparedAsLinear(t *testing.T) {
	// The same two parameters, stated in the symbols the shared selection picks for
	// a pair whose names already own n and m.
	statedElsewhere := sequential()
	statedElsewhere.Expression = "1 + p + q"
	statedElsewhere.Dimension = analysis.Dimension{Name: "n", Symbol: "p", Definition: "p = len(n)"}
	statedElsewhere.InnerDimension = analysis.Dimension{Name: "m", Symbol: "q", Definition: "q = len(m)"}

	for name, bound := range map[string]analysis.Bound{
		"the canonical pair of traversals": sequential(),
		"a pair stated in p and q":         statedElsewhere,
	} {
		fact := complexityqa.FactOf(complexityqa.Declaration{Name: "Sums", Bound: bound})
		if !fact.Supported() || fact.Growth != complexityqa.GrowthLinear {
			t.Errorf("%s: bound %+v yielded %+v, want the linear class", name, bound, fact)
		}
		if !fact.Established {
			t.Errorf("%s: the fact is not established: %+v", name, fact)
		}
		if fact.Dimension != bound.Dimension || fact.InnerDimension != bound.InnerDimension {
			t.Errorf("%s: the fact carried %q and %q, want %q and %q", name,
				fact.Dimension, fact.InnerDimension, bound.Dimension, bound.InnerDimension)
		}
		if verdict := complexityqa.Compare(selected(), fact); verdict != complexityqa.VerdictOver {
			t.Errorf("%s: verdict = %v, want %v", name, verdict, complexityqa.VerdictOver)
		}
	}

	// The same additive sum over two conditional byte lengths. The fact keeps the
	// linear class and both sizes, but a byte pair is never established: its
	// assumptions leave every budget inconclusive.
	bytePairElsewhere := sequentialBytes()
	bytePairElsewhere.Expression = "1 + p + q"
	bytePairElsewhere.Dimension = analysis.Dimension{Name: "n", Symbol: "p", Definition: "p = len(n) in bytes"}
	bytePairElsewhere.InnerDimension = analysis.Dimension{Name: "m", Symbol: "q", Definition: "q = len(m) in bytes"}

	for name, bound := range map[string]analysis.Bound{
		"the canonical pair of byte lengths": sequentialBytes(),
		"a byte pair stated in p and q":      bytePairElsewhere,
	} {
		fact := complexityqa.FactOf(complexityqa.Declaration{Name: "Sums", Bound: bound})
		if fact.Growth != complexityqa.GrowthLinear {
			t.Errorf("%s: bound %+v yielded %+v, want the linear class", name, bound, fact)
		}
		if fact.Established {
			t.Errorf("%s: a conditional byte-pair fact was read as established: %+v", name, fact)
		}
		if fact.Dimension != bound.Dimension || fact.InnerDimension != bound.InnerDimension {
			t.Errorf("%s: the fact carried %q and %q, want %q and %q", name,
				fact.Dimension, fact.InnerDimension, bound.Dimension, bound.InnerDimension)
		}
		if verdict := complexityqa.Compare(selected(), fact); verdict != complexityqa.VerdictInconclusive {
			t.Errorf("%s: verdict = %v, want %v", name, verdict, complexityqa.VerdictInconclusive)
		}
	}

	// The product of the very same two sizes: a different claim, and the class the
	// nested class is compared in, not this one's.
	product := sequential()
	product.Expression = "1 + n·(m + 1)"

	bodyCount := sequential()
	bodyCount.Expression = "1 + n·m"

	singleSize := sequential()
	singleSize.Expression = "1 + n"

	swapped := sequential()
	swapped.Expression = "1 + m + n"
	swapped.Dimension = analysis.Dimension{Name: "ys", Symbol: "m", Definition: "m = len(ys)"}
	swapped.InnerDimension = analysis.Dimension{Name: "xs", Symbol: "n", Definition: "n = len(xs)"}

	sameParameter := sequential()
	sameParameter.InnerDimension = analysis.Dimension{Name: "xs", Symbol: "m", Definition: "m = len(xs)"}

	wrongSymbol := sequential()
	wrongSymbol.Expression = "1 + n + p"
	wrongSymbol.InnerDimension = analysis.Dimension{Name: "ys", Symbol: "p", Definition: "p = len(ys)"}

	definitionElsewhere := sequential()
	definitionElsewhere.InnerDimension.Definition = "m = len(xs)"

	blankName := sequential()
	blankName.InnerDimension.Name = "_"

	noInner := sequential()
	noInner.InnerDimension = analysis.Dimension{}

	conditional := sequential()
	conditional.Certainty = analysis.CertaintyConditional
	conditional.Assumptions = []string{"the predeclared name is not shadowed"}

	pendingAssumption := sequential()
	pendingAssumption.Assumptions = []string{"the predeclared name is not shadowed"}

	unevidenced := sequential()
	unevidenced.Evidence = nil

	establishedBytePair := sequentialBytes()
	establishedBytePair.Certainty = analysis.CertaintyEstablished
	establishedBytePair.Assumptions = nil

	noAssumptionBytePair := sequentialBytes()
	noAssumptionBytePair.Assumptions = nil

	blankAssumptionBytePair := sequentialBytes()
	blankAssumptionBytePair.Assumptions = []string{" "}

	mixedBytePair := sequentialBytes()
	mixedBytePair.Dimension.Definition = "n = len(text)"

	wrongSymbolBytePair := sequentialBytes()
	wrongSymbolBytePair.Expression = "1 + n + p"
	wrongSymbolBytePair.InnerDimension = analysis.Dimension{Name: "data", Symbol: "p", Definition: "p = len(data) in bytes"}

	productBytePair := sequentialBytes()
	productBytePair.Expression = "1 + n·(m + 1)"

	duplicateNameBytePair := sequentialBytes()
	duplicateNameBytePair.InnerDimension = analysis.Dimension{Name: "text", Symbol: "m", Definition: "m = len(text) in bytes"}

	blankNameBytePair := sequentialBytes()
	blankNameBytePair.InnerDimension.Name = "_"

	noInnerBytePair := sequentialBytes()
	noInnerBytePair.InnerDimension = analysis.Dimension{}

	unevidencedBytePair := sequentialBytes()
	unevidencedBytePair.Evidence = nil

	refused := map[string]analysis.Bound{
		"the nested product over the same sizes":         product,
		"the body count instead of the bound":            bodyCount,
		"one size of the sum stated alone":               singleSize,
		"the two lengths in the other order":             swapped,
		"both lengths over one parameter":                sameParameter,
		"a symbol the shared selection rejects":          wrongSymbol,
		"a definition of another parameter":              definitionElsewhere,
		"a name that is the blank identifier":            blankName,
		"a missing second size":                          noInner,
		"a conditional sequential bound":                 conditional,
		"an established bound with a pending assumption": pendingAssumption,
		"a sequential bound with no evidence":            unevidenced,
		"a byte pair claiming to be established":         establishedBytePair,
		"a byte pair resting on no assumption":           noAssumptionBytePair,
		"a byte pair resting on a blank assumption":      blankAssumptionBytePair,
		"a slice length beside a byte length":            mixedBytePair,
		"a byte pair in a rejected symbol":               wrongSymbolBytePair,
		"a byte pair stated as the product":              productBytePair,
		"a byte pair over one parameter":                 duplicateNameBytePair,
		"a byte pair whose name is blank":                blankNameBytePair,
		"a byte pair with no second size":                noInnerBytePair,
		"a byte pair with no evidence":                   unevidencedBytePair,
	}
	for name, bound := range refused {
		fact := complexityqa.FactOf(complexityqa.Declaration{Name: "Sums", Bound: bound})
		if fact.Supported() {
			t.Errorf("%s: bound %+v yielded a supported fact %+v", name, bound, fact)
		}
		if verdict := complexityqa.Compare(selected(), fact); verdict != complexityqa.VerdictInconclusive {
			t.Errorf("%s: verdict = %v, want %v", name, verdict, complexityqa.VerdictInconclusive)
		}
	}
}

// TestTriangularFactIsProjectedNotProven covers the one triangular bound the analyzer
// reports, which is conditional on the len precondition.
//
// Reasoning: the fact carries the class the comparison orders and the size the bound
// states, so a report can name what the declaration grows in, and it is not established,
// which is what keeps the constant budget inconclusive instead of reading a conditional
// bound as a proven exceedance. The symbol is the size local the loops guard on rather
// than a letter picked from the parameter, so a renamed declaration projects the same
// way.
func TestTriangularFactIsProjectedNotProven(t *testing.T) {
	renamed := triangular()
	renamed.Expression = "1 + k²"
	renamed.Dimension = analysis.Dimension{Name: "xs", Symbol: "k", Definition: "k = len(xs)"}

	for name, bound := range map[string]analysis.Bound{"a size stated in n": triangular(), "a size stated in k": renamed} {
		fact := complexityqa.FactOf(complexityqa.Declaration{Name: "Pairs", Bound: bound})
		if fact.Growth != complexityqa.GrowthPolynomial {
			t.Errorf("%s: bound %+v yielded %+v, want the polynomial class", name, bound, fact)
		}
		if fact.Established {
			t.Errorf("%s: a conditional triangular bound was read as established: %+v", name, fact)
		}
		if fact.Dimension != bound.Dimension {
			t.Errorf("%s: the fact carried %+v, want %+v", name, fact.Dimension, bound.Dimension)
		}
		if verdict := complexityqa.Compare(selected(), fact); verdict != complexityqa.VerdictInconclusive {
			t.Errorf("%s: verdict = %v, want %v", name, verdict, complexityqa.VerdictInconclusive)
		}
	}
}

// TestTriangularFactsFailClosed covers every way a triangular bound can fail to be the
// one fact the analyzer reports. Each yields no growth class at all, so none is ever an
// exceedance: a fabricated expression, a class that disagrees with the expression or the
// dimension beside it, a dimension whose two names are not distinct plain identifiers, a
// definition not built from the parameter and the symbol alone, a missing rule, a second
// size, and a certainty the pair's proof never states — established, conditional on
// nothing, conditional on some other precondition, or conditional on two — are each a
// claim nobody can check.
func TestTriangularFactsFailClosed(t *testing.T) {
	noDimension := triangular()
	noDimension.Dimension = analysis.Dimension{}
	emptySymbol := triangular()
	emptySymbol.Dimension.Symbol = "   "
	blankName := triangular()
	blankName.Dimension.Name = "_"
	sharedName := triangular()
	sharedName.Dimension.Name = "n"
	sharedName.Dimension.Definition = "n = len(n)"
	numericSymbol := triangular()
	numericSymbol.Dimension.Symbol = "0"
	numericSymbol.Expression = "1 + 0²"
	definesANumber := triangular()
	definesANumber.Dimension.Definition = "0 = len(values)"
	contradictory := triangular()
	contradictory.Expression = "1"
	unproved := triangular()
	unproved.Certainty = analysis.CertaintyUnknown
	invented := triangular()
	invented.Certainty = analysis.CertaintyEstablished
	conflicted := invented
	invented.Assumptions = nil
	unconditional := triangular()
	unconditional.Assumptions = nil
	foreignAssumption := triangular()
	foreignAssumption.Assumptions = []string{"the values are distinct"}
	twoAssumptions := triangular()
	twoAssumptions.Assumptions = append(twoAssumptions.Assumptions, "the values are distinct")
	unevidenced := triangular()
	unevidenced.Evidence = nil
	fabricated := triangular()
	fabricated.Growth = analysis.GrowthNone
	wrongExpression := triangular()
	wrongExpression.Expression = "1 + n"
	innerDimension := triangular()
	innerDimension.InnerDimension = analysis.Dimension{Name: "ys", Symbol: "m", Definition: "m = len(ys)"}
	nameMismatch := triangular()
	nameMismatch.Dimension.Name = "xs"

	cases := map[string]analysis.Bound{
		"a triangular class with no dimension":          noDimension,
		"a triangular class whose symbol is blank":      emptySymbol,
		"a triangular class whose name is blank":        blankName,
		"a triangular class stating one name twice":     sharedName,
		"a triangular symbol that is not an identifier": numericSymbol,
		"a triangular definition that defines a number": definesANumber,
		"a triangular class stating the constant":       contradictory,
		"a triangular bound of unknown certainty":       unproved,
		"a triangular bound claiming to be established": invented,
		"established with a pending assumption":         conflicted,
		"a triangular bound conditional on nothing":     unconditional,
		"a triangular bound on some other precondition": foreignAssumption,
		"a triangular bound on two preconditions":       twoAssumptions,
		"a triangular bound with no evidence":           unevidenced,
		"a triangular expression with no growth class":  fabricated,
		"a triangular class with the wrong expression":  wrongExpression,
		"a triangular class with an inner dimension":    innerDimension,
		"a triangular definition over another name":     nameMismatch,
	}
	for name, bound := range cases {
		t.Run(name, func(t *testing.T) {
			fact := complexityqa.FactOf(complexityqa.Declaration{Name: "Pairs", Bound: bound})
			if fact.Supported() || fact.Growth != complexityqa.GrowthUnknown {
				t.Errorf("bound %+v yielded a fact %+v", bound, fact)
			}
			if verdict := complexityqa.Compare(selected(), fact); verdict != complexityqa.VerdictInconclusive {
				t.Errorf("verdict = %v, want %v", verdict, complexityqa.VerdictInconclusive)
			}
		})
	}
}

// TestUnsupportedBoundsAreNeverAPass covers every shape of "no bound here". Each
// of them must fail closed, because a missing, unknown, conditional, unevidenced,
// or self-contradictory bound says nothing about whether the declaration fits the
// budget.
func TestUnsupportedBoundsAreNeverAPass(t *testing.T) {
	blank := constant()
	blank.Evidence = []string{""}
	whitespace := constant()
	whitespace.Evidence = []string{"   ", "\t"}
	mixedEvidence := constant()
	mixedEvidence.Evidence = []string{"a real rule", " "}
	partialEvidence := constant()
	partialEvidence.Evidence = []string{"", "a real rule"}
	// An upper bound is the relation a data-dependent cumulative figure carries beside
	// Θ, and no bound the analysis ever states carries it. Were one to reach the
	// adapter it would have to fail closed, because an upper bound is not a tight
	// result and a budget that read it as one would compare the wrong quantity.
	upperBound := linear()
	upperBound.Kind = analysis.BigO

	cases := map[string]analysis.Bound{
		"an upper bound relation":                              upperBound,
		"the zero bound":                                       unknown(),
		"a bound of unknown kind":                              {Expression: "1", Certainty: analysis.CertaintyEstablished, Evidence: []string{"a rule"}},
		"a bound with no evidence":                             {Kind: analysis.Theta, Expression: "1", Certainty: analysis.CertaintyEstablished},
		"a bound whose only evidence is blank":                 blank,
		"a bound whose evidence is whitespace":                 whitespace,
		"a bound whose evidence mixes a real rule and a blank": mixedEvidence,
		"a bound whose evidence list starts blank":             partialEvidence,
		"a conditional bound":                                  conditional(),
		"an established bound still carrying an assumption":    inconsistent(),
		"a bound outside the closed case":                      {Kind: analysis.Theta, Expression: "1", Certainty: analysis.CertaintyUnknown},
		"a constant class carrying a growing dimension": {
			Kind:       analysis.Theta,
			Expression: "1",
			Growth:     analysis.GrowthConstant,
			Dimension: analysis.Dimension{
				Name: "values", Symbol: "n", Definition: "n = len(values)",
			},
			Certainty: analysis.CertaintyEstablished,
			Evidence:  []string{"a rule"},
		},
	}
	for name, bound := range cases {
		t.Run(name, func(t *testing.T) {
			fact := complexityqa.FactOf(complexityqa.Declaration{Name: "Answer", Bound: bound})
			if fact.Supported() {
				t.Errorf("bound %+v yielded a supported fact %+v", bound, fact)
			}
			if verdict := complexityqa.Compare(selected(), fact); verdict != complexityqa.VerdictInconclusive {
				t.Errorf("verdict = %v, want %v", verdict, complexityqa.VerdictInconclusive)
			}
		})
	}
}

// TestEvidenceMustNameARule covers the fail-closed evidence guard specifically: a
// non-empty evidence list is not evidence when its entries are empty or blank, so
// an "established" bound carrying none of them is never a fact.
func TestEvidenceMustNameARule(t *testing.T) {
	for name, evidence := range map[string][]string{
		"one empty entry":    {""},
		"one blank entry":    {"  "},
		"a blank and a real": {"", "a real rule"},
		"a real and a blank": {"a real rule", ""},
	} {
		bound := constant()
		bound.Evidence = evidence
		if fact := complexityqa.FactOf(complexityqa.Declaration{Name: "Answer", Bound: bound}); fact.Supported() {
			t.Errorf("%s: evidence %+v yielded a supported fact %+v", name, evidence, fact)
		}
	}
	// A real rule is enough on its own, so the guard is not a blanket refusal.
	bound := constant()
	bound.Evidence = []string{"every statement in the body is supported"}
	if fact := complexityqa.FactOf(complexityqa.Declaration{Name: "Answer", Bound: bound}); !fact.Supported() {
		t.Errorf("a bound with one real rule was not supported: %+v", fact)
	}
}

// TestFactSupportedAdmitsOnlyImplementedClasses covers Fact.Supported directly,
// which Compare only reaches through: a fact is supported only for a growth class
// this package implements, established with a real rule behind it.
//
// The class is admitted by the implemented constants rather than by excluding the
// unknown one, so a value no rule produced is not supported even when it carries
// everything else a fact needs. Before this the guard only tested that the class
// was not GrowthUnknown, and an out-of-range value with evidence read as a bound.
func TestFactSupportedAdmitsOnlyImplementedClasses(t *testing.T) {
	evidence := []string{"a rule"}
	for _, growth := range []complexityqa.Growth{
		complexityqa.GrowthConstant, complexityqa.GrowthLogarithmic, complexityqa.GrowthLinear,
		complexityqa.GrowthPolynomial, complexityqa.GrowthExponential,
	} {
		fact := complexityqa.Fact{Growth: growth, Established: true, Evidence: evidence}
		if !fact.Supported() {
			t.Errorf("%s: fact %+v is not supported", growth, fact)
		}
	}
	for name, fact := range map[string]complexityqa.Fact{
		"no class":                {Established: true, Evidence: evidence},
		"a class past the last":   {Growth: complexityqa.Growth(99), Established: true, Evidence: evidence},
		"a class below the first": {Growth: complexityqa.Growth(-1), Established: true, Evidence: evidence},
		"an implemented class but not established": {
			Growth: complexityqa.GrowthLinear, Evidence: evidence,
		},
		"an implemented class but unevidenced": {
			Growth: complexityqa.GrowthLinear, Established: true,
		},
	} {
		if fact.Supported() {
			t.Errorf("%s: fact %+v is supported, want unsupported", name, fact)
		}
	}
}

// TestNoBudgetIsNeverAPass covers the bare check: with nothing selected there is
// no policy to compare against, so the comparison decides nothing whatever the
// bound is.
func TestNoBudgetIsNeverAPass(t *testing.T) {
	fact := complexityqa.FactOf(complexityqa.Declaration{Name: "Answer", Bound: constant()})
	if verdict := complexityqa.Compare(complexityqa.Budget{}, fact); verdict != complexityqa.VerdictInconclusive {
		t.Errorf("the zero budget: verdict = %v, want %v", verdict, complexityqa.VerdictInconclusive)
	}
	var none complexityqa.Budget
	if none.Selected() {
		t.Error("the zero budget reports itself selected")
	}
	if selected().Kind.String() != "constant time" || none.Kind.String() != "no budget" {
		t.Error("the budget kinds do not name themselves")
	}
}

// TestTheOnlyBudgetTokenIsASCII covers the CLI contract's one value: the budget is
// selected with the ASCII token, which is not a mathematical expression, so the
// package names it and never carries a limit string a caller could fill with an
// expression.
func TestTheOnlyBudgetTokenIsASCII(t *testing.T) {
	if complexityqa.BudgetTokenConstant != "constant" {
		t.Errorf("the budget token is %q, want %q", complexityqa.BudgetTokenConstant, "constant")
	}
	for _, value := range complexityqa.BudgetTokenConstant {
		if value > 0x7f {
			t.Errorf("the budget token carries the non-ASCII byte %q", value)
		}
	}
}

// TestExpressionIsNotParsed covers the one rule the comparator is not allowed to
// break: a bound's expression is compared as a closed typed case, never read as
// an input-size symbol. Only the exact "1" constant case yields a growth class,
// so a bound carrying any other expression — however it is spelled — yields no
// fact, and no violation is inferred from it.
func TestExpressionIsNotParsed(t *testing.T) {
	for _, expression := range []string{"", "n", "2n", "n^2", "1 ", " 1", "Θ(1)", "log n", "1+n"} {
		bound := constant()
		bound.Expression = expression
		fact := complexityqa.FactOf(complexityqa.Declaration{Name: "Answer", Bound: bound})
		if fact.Supported() {
			t.Errorf("expression %q yielded a supported fact %+v", expression, fact)
		}
		if verdict := complexityqa.Compare(selected(), fact); verdict != complexityqa.VerdictInconclusive {
			t.Errorf("expression %q: verdict = %v, want %v", expression, verdict, complexityqa.VerdictInconclusive)
		}
	}
}

// TestSyntheticOverBudgetVerdict exercises the comparator's over-budget verdict
// across the full closed set of growth classes. The analyzer proves constant,
// linear, and logarithmic bounds today — TestLinearBudgetIsAProvenExceedance and
// TestLogarithmicBudgetIsAProvenExceedance cover the latter two on real facts — so
// the classes above logarithmic here stand in for the growth classes a future
// analyzer will report, and are not analyzer output.
//
// A class that grows faster than a constant is Over, and the absence of a class
// is Inconclusive rather than being read as a fit; the synthetic cases prove the
// comparator states that closed order over every class.
func TestSyntheticOverBudgetVerdict(t *testing.T) {
	cases := []struct {
		growth  complexityqa.Growth
		verdict complexityqa.Verdict
	}{
		{complexityqa.GrowthConstant, complexityqa.VerdictWithin},
		{complexityqa.GrowthLogarithmic, complexityqa.VerdictOver},
		{complexityqa.GrowthLinear, complexityqa.VerdictOver},
		{complexityqa.GrowthPolynomial, complexityqa.VerdictOver},
		{complexityqa.GrowthExponential, complexityqa.VerdictOver},
		{complexityqa.GrowthUnknown, complexityqa.VerdictInconclusive},
		{complexityqa.Growth(99), complexityqa.VerdictInconclusive},
	}
	for _, testCase := range cases {
		fact := complexityqa.Fact{
			Growth:      testCase.growth,
			Established: true,
			Evidence:    []string{"a synthetic growth fact"},
		}
		if verdict := complexityqa.Compare(selected(), fact); verdict != testCase.verdict {
			t.Errorf("%s: verdict = %v, want %v", testCase.growth, verdict, testCase.verdict)
		}
	}
	// An unsupported fact is Inconclusive whatever class it names, so a class
	// alone is never a decision.
	for _, growth := range []complexityqa.Growth{
		complexityqa.GrowthConstant, complexityqa.GrowthLinear,
	} {
		for name, fact := range map[string]complexityqa.Fact{
			"not established":                   {Growth: growth, Evidence: []string{"a rule"}},
			"no evidence":                       {Growth: growth, Established: true},
			"blank evidence":                    {Growth: growth, Established: true, Evidence: []string{" "}},
			"neither established nor evidenced": {Growth: growth},
		} {
			if verdict := complexityqa.Compare(selected(), fact); verdict != complexityqa.VerdictInconclusive {
				t.Errorf("%s for %s: verdict = %v, want %v", name, growth, verdict,
					complexityqa.VerdictInconclusive)
			}
		}
	}
}

// TestSyntheticAggregationWithAProvenViolation covers the run-level precedence:
// a proven exceedance decides the outcome whatever else the run carries, and its
// finding survives alongside the rest.
func TestSyntheticAggregationWithAProvenViolation(t *testing.T) {
	findings := []complexityqa.Finding{
		{Declaration: complexityqa.Declaration{Name: "Answer"}, Verdict: complexityqa.VerdictWithin},
		{Declaration: complexityqa.Declaration{Name: "Sort"}, Verdict: complexityqa.VerdictOver,
			Fact: complexityqa.Fact{Growth: complexityqa.GrowthLinear, Established: true, Evidence: []string{"synthetic"}}},
		{Declaration: complexityqa.Declaration{Name: "Opaque"}, Verdict: complexityqa.VerdictInconclusive},
	}
	summary := complexityqa.Aggregate(selected(), complexityqa.Run{Findings: findings}, 0, 0)

	if summary.Outcome != complexityqa.OutcomeNeedsImprovement {
		t.Errorf("outcome = %v, want %v", summary.Outcome, complexityqa.OutcomeNeedsImprovement)
	}
	if summary.Counts.Within != 1 || summary.Counts.Over != 1 || summary.Counts.Inconclusive != 1 {
		t.Errorf("counts = %+v, want one of each verdict", summary.Counts)
	}
	if len(summary.Findings) != 3 {
		t.Errorf("%d findings retained, want all 3", len(summary.Findings))
	}
}

// TestAggregationPrecedence covers the precedence between the four ways a run can
// fail to pass: a violation outranks a knowledge gap, and a knowledge gap outranks
// a run that looks clean because it evaluated too little.
func TestAggregationPrecedence(t *testing.T) {
	over := []complexityqa.Finding{{Verdict: complexityqa.VerdictOver}}
	within := []complexityqa.Finding{{Verdict: complexityqa.VerdictWithin}}
	inconclusive := []complexityqa.Finding{{Verdict: complexityqa.VerdictInconclusive}}

	cases := []struct {
		name     string
		budget   complexityqa.Budget
		findings []complexityqa.Finding
		gaps     int
		typeGaps int
		want     complexityqa.Outcome
	}{
		{"a violation with a gap", selected(), over, 1, 0, complexityqa.OutcomeNeedsImprovement},
		{"a violation with a type gap", selected(), over, 0, 1, complexityqa.OutcomeNeedsImprovement},
		{"a violation with no budget", complexityqa.Budget{}, over, 0, 0, complexityqa.OutcomeNeedsImprovement},
		{"a gap with everything else clean", selected(), within, 1, 0, complexityqa.OutcomeInconclusive},
		{"a type gap with everything else clean", selected(), within, 0, 1, complexityqa.OutcomeInconclusive},
		{"an unevaluated declaration", selected(), inconclusive, 0, 0, complexityqa.OutcomeInconclusive},
		{"no budget, everything clean", complexityqa.Budget{}, within, 0, 0, complexityqa.OutcomeInconclusive},
		{"nothing evaluated at all", selected(), nil, 0, 0, complexityqa.OutcomeInconclusive},
		{"an empty selection with a budget", selected(), nil, 0, 0, complexityqa.OutcomeInconclusive},
		{"everything evaluated and within", selected(), within, 0, 0, complexityqa.OutcomePass},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			summary := complexityqa.Aggregate(testCase.budget,
				complexityqa.Run{Findings: testCase.findings}, testCase.gaps, testCase.typeGaps)
			if summary.Outcome != testCase.want {
				t.Errorf("outcome = %v, want %v", summary.Outcome, testCase.want)
			}
		})
	}
}

// TestBudgetedEvaluatesEveryDeclaration covers the evaluator's entry point: one
// finding per declaration, in the order they were given, each carrying its own
// verdict and the reason a reader needs. A declaration is evaluated on its own,
// so one that cannot be compared does not affect its neighbours.
func TestBudgetedEvaluatesEveryDeclaration(t *testing.T) {
	declarations := []complexityqa.Declaration{
		{File: "demo.go", Line: 4, Name: "func Answer", Bound: constant()},
		{File: "demo.go", Line: 9, Name: "func Length", Bound: conditional()},
		{File: "demo.go", Line: 15, Name: "func Width", Bound: unknown()},
	}

	t.Run("with a budget selected", func(t *testing.T) {
		findings := complexityqa.Budgeted(selected(), declarations).Findings
		if len(findings) != len(declarations) {
			t.Fatalf("%d findings, want one per declaration", len(findings))
		}
		want := []complexityqa.Verdict{complexityqa.VerdictWithin, complexityqa.VerdictInconclusive,
			complexityqa.VerdictInconclusive}
		for index, finding := range findings {
			if finding.Verdict != want[index] {
				t.Errorf("%s: verdict = %v, want %v", declarations[index].Name, finding.Verdict, want[index])
			}
			carried := finding.Declaration
			if carried.Name != declarations[index].Name || carried.Line != declarations[index].Line ||
				carried.File != declarations[index].File || carried.Bound.Expression != declarations[index].Bound.Expression {
				t.Errorf("%d: the finding does not carry the declaration it is about", index)
			}
			if finding.Reason == "" && finding.Verdict != complexityqa.VerdictWithin {
				t.Errorf("%s: the finding carries no reason", declarations[index].Name)
			}
			if !finding.Verdict.Decides() {
				t.Errorf("%s: the verdict decides nothing", declarations[index].Name)
			}
		}
		// A declaration within the budget needs no explanation: the bound on its
		// own line already says what happened, so a reason there would repeat it.
		if findings[0].Reason != "" {
			t.Errorf("the within finding repeats itself: %q", findings[0].Reason)
		}
		// The conditional finding names the cause a reader acts on: the bound is
		// present, it is not established, and the assumption it rests on is the one
		// the analysis stated rather than a generic sentence about assumptions.
		if !strings.Contains(findings[1].Reason, "conditional") ||
			!strings.Contains(findings[1].Reason, conditional().Assumptions[0]) {
			t.Errorf("the conditional reason does not name its cause: %q", findings[1].Reason)
		}
		if findings[1].Conditional != true {
			t.Error("the conditional finding is not marked conditional")
		}
		if findings[2].Reason == "" {
			t.Error("the unknown finding carries no reason at all")
		}
	})

	t.Run("the unknown reason is the analysis's own", func(t *testing.T) {
		declarations := []complexityqa.Declaration{
			{Name: "func Length", Bound: conditional(), Reason: "len of a slice, conditional on the " +
				"predeclared built-in not being shadowed elsewhere in the package"},
			{Name: "func Total", Bound: unknown(), Reason: "the body contains a loop over a slice"},
			{Name: "func Silent", Bound: unknown()},
		}
		findings := complexityqa.Budgeted(selected(), declarations).Findings
		// The conditional cause is named, and it is the specific assumption the
		// bound carries: len(s) is conditional on the predeclared name not being
		// shadowed, which is what a reader would have to check.
		if !strings.Contains(findings[0].Reason, "shadowed") {
			t.Errorf("the conditional reason does not name its cause: %q", findings[0].Reason)
		}
		// The specific unsupported construct the analysis named reaches the reader.
		if !strings.Contains(findings[1].Reason, "loop over a slice") {
			t.Errorf("the unknown finding does not carry the analysis's reason: %q", findings[1].Reason)
		}
		// A declaration whose analysis carried no explanation still says something
		// rather than printing nothing at all.
		if findings[2].Reason == "" {
			t.Error("a declaration with no analysis reason carries no finding reason")
		}
	})

	t.Run("with no budget selected", func(t *testing.T) {
		findings := complexityqa.Budgeted(complexityqa.Budget{}, declarations).Findings
		for _, finding := range findings {
			if finding.Verdict != complexityqa.VerdictInconclusive {
				t.Errorf("%s: verdict = %v, want %v", finding.Declaration.Name, finding.Verdict,
					complexityqa.VerdictInconclusive)
			}
			// "No budget selected" is stated once for the run, not repeated on
			// every declaration line.
			if finding.Reason != "" {
				t.Errorf("the %s reason repeats the run-level statement: %q",
					finding.Declaration.Name, finding.Reason)
			}
		}
	})

	t.Run("with nothing to evaluate", func(t *testing.T) {
		run := complexityqa.Budgeted(selected(), nil)
		if len(run.Findings) != 0 || len(run.Skipped) != 0 || len(run.Partial) != 0 {
			t.Errorf("run = %+v, want nothing evaluated", run)
		}
	})
}

// TestGrowthClassesAreNamed covers the words the comparator's report renders:
// every class names itself, and an unknown class says so rather than reaching a
// reader as a placeholder.
func TestGrowthClassesAreNamed(t *testing.T) {
	classes := map[complexityqa.Growth]string{
		complexityqa.GrowthConstant:    "Θ(1)",
		complexityqa.GrowthLogarithmic: "Θ(log n)",
		complexityqa.GrowthLinear:      "Θ(n)",
		complexityqa.GrowthPolynomial:  "Θ(n^k), k > 1",
		complexityqa.GrowthExponential: "Θ(c^n)",
		complexityqa.GrowthUnknown:     "unknown growth",
	}
	for growth, want := range classes {
		if growth.String() != want {
			t.Errorf("%d renders %q, want %q", growth, growth.String(), want)
		}
	}
	// A reason names the class it rests on, so a class must reach a decision
	// rather than fall through to an undecided one.
	for growth := range classes {
		fact := complexityqa.Fact{Growth: growth, Established: true, Evidence: []string{"a synthetic fact"}}
		verdict := complexityqa.Compare(selected(), fact)
		if growth == complexityqa.GrowthUnknown {
			if verdict != complexityqa.VerdictInconclusive {
				t.Errorf("an unknown class: verdict = %v, want %v", verdict, complexityqa.VerdictInconclusive)
			}
			continue
		}
		if !verdict.Decides() {
			t.Errorf("%s: verdict = %v, want a decision", growth, verdict)
		}
	}
}

// TestVerdictsAndBudgetsAreNamed covers the words a report renders, so no outcome
// reaches a reader as an unnamed value.
func TestVerdictsAndBudgetsAreNamed(t *testing.T) {
	named := map[complexityqa.Verdict]string{
		complexityqa.VerdictWithin:       "within budget",
		complexityqa.VerdictOver:         "over budget",
		complexityqa.VerdictInconclusive: "inconclusive",
	}
	for verdict, want := range named {
		if verdict.String() != want {
			t.Errorf("verdict %d renders %q, want %q", verdict, verdict.String(), want)
		}
	}
	outcomes := map[complexityqa.Outcome]string{
		complexityqa.OutcomePass:             "pass",
		complexityqa.OutcomeNeedsImprovement: "needs improvement",
		complexityqa.OutcomeInconclusive:     "inconclusive",
	}
	for outcome, want := range outcomes {
		if outcome.String() != want {
			t.Errorf("outcome %d renders %q, want %q", outcome, outcome.String(), want)
		}
	}
	if selected().Kind.String() != "constant time" {
		t.Errorf("the constant budget kind renders %q, want %q", selected().Kind.String(), "constant time")
	}
}

// TestTheZeroValuesDecideNothing covers the fail-closed default: every typed
// value this package produces decides nothing until it is filled in, so a value
// a caller forgot to set cannot read as a pass or a budget.
func TestTheZeroValuesDecideNothing(t *testing.T) {
	var verdict complexityqa.Verdict
	var outcome complexityqa.Outcome
	var fact complexityqa.Fact
	var kind complexityqa.BudgetKind
	if verdict.Decides() {
		t.Error("the zero verdict reports itself as a decision")
	}
	if verdict.String() != "not evaluated" {
		t.Errorf("the zero verdict renders %q, want %q", verdict.String(), "not evaluated")
	}
	if outcome.String() != "not evaluated" {
		t.Errorf("the zero outcome renders %q, want %q", outcome.String(), "not evaluated")
	}
	if fact.Supported() {
		t.Error("the zero fact reports itself supported")
	}
	if kind.String() != "no budget" {
		t.Errorf("the zero budget kind renders %q, want %q", kind.String(), "no budget")
	}
	if (complexityqa.GrowthUnknown).String() != "unknown growth" {
		t.Errorf("the zero growth renders %q, want %q", complexityqa.GrowthUnknown.String(), "unknown growth")
	}
	summary := complexityqa.Aggregate(complexityqa.Budget{}, complexityqa.Run{}, 0, 0)
	if summary.Outcome != complexityqa.OutcomeInconclusive || summary.Counts.Evaluated != 0 {
		t.Errorf("an empty aggregate = %+v, want inconclusive with no evaluation", summary)
	}
}

// TestCountsSeparateEstablishedConditionalAndUnknown covers the tally a report
// states: established, conditional, and unknown are three different things and
// are counted as three different things, on a bare check as much as on one with a
// budget. A declaration with no bound is unknown, which is not the same statement
// as no budget having been selected.
func TestCountsSeparateEstablishedConditionalAndUnknown(t *testing.T) {
	established := constant()
	conditionalBound := conditional()
	findings := complexityqa.Budgeted(selected(), []complexityqa.Declaration{
		{Name: "func Answer", Bound: established},
		{Name: "func Length", Bound: conditionalBound},
		{Name: "func Total", Bound: unknown(), Reason: "the body contains a loop"},
		{Name: "func Width", Bound: unknown(), Reason: "a call to an unresolved import"},
	}).Findings
	summary := complexityqa.Aggregate(selected(), complexityqa.Run{Findings: findings}, 0, 0)

	counts := summary.Counts
	if counts.Evaluated != 4 || counts.Within != 1 || counts.Over != 0 || counts.Inconclusive != 3 {
		t.Errorf("verdict counts = %+v, want 4 evaluated, 1 within, 3 inconclusive", counts)
	}
	if counts.Established != 1 {
		t.Errorf("established = %d, want 1", counts.Established)
	}
	if counts.Conditional != 1 {
		t.Errorf("conditional = %d, want 1", counts.Conditional)
	}
	if counts.Unknown != 2 {
		t.Errorf("unknown = %d, want 2", counts.Unknown)
	}
	// The three are disjoint and together account for every evaluated
	// declaration, so a reader can add them up and get the tally back.
	if counts.Established+counts.Conditional+counts.Unknown != counts.Evaluated {
		t.Errorf("the split does not account for every declaration: %+v", counts)
	}
	if counts.Assessed != counts.Established+counts.Conditional {
		t.Errorf("assessed = %d, want established plus conditional: %+v", counts.Assessed, counts)
	}
	// An unknown declaration is not a pass, and it is a different statement from
	// a run with no budget at all.
	if summary.Outcome != complexityqa.OutcomeInconclusive {
		t.Errorf("outcome = %v, want %v", summary.Outcome, complexityqa.OutcomeInconclusive)
	}
	unbudgeted := complexityqa.Aggregate(complexityqa.Budget{}, complexityqa.Run{Findings: findings}, 0, 0)
	if unbudgeted.Counts.Unknown != 2 || unbudgeted.Counts.Conditional != 1 {
		t.Errorf("the bare check lost the split: %+v", unbudgeted.Counts)
	}
}

// statement is one direct statement of a body the analysis reported a result for.
func statement(line int, bound analysis.Bound, reason string) complexityqa.Statement {
	return complexityqa.Statement{Line: line, Bound: bound, Reason: reason}
}

// marked is one such statement that a directive names, as the caller marks it by
// identity rather than by the line it happens to be on.
func marked(line int, bound analysis.Bound, reason string) complexityqa.Statement {
	marked := statement(line, bound, reason)
	marked.Excluded = true
	return marked
}

// TestAWholeExclusionIsReportedNotDecided covers what an exclusion at declaration
// granularity costs the run: the declaration is reported with its verified
// identity, its location, and the reason, it is counted apart, and it reaches no
// verdict of its own.
func TestAWholeExclusionIsReportedNotDecided(t *testing.T) {
	run := complexityqa.Budgeted(selected(), []complexityqa.Declaration{
		{
			File: "demo.go", Line: 4, Name: "func Audit", Bound: unknown(),
			Skip: complexityqa.Skip{Whole: true, Line: 3, Reason: "the vendor API is opaque"},
		},
		{File: "demo.go", Line: 9, Name: "func Answer", Bound: constant()},
	})
	summary := complexityqa.Aggregate(selected(), run, 0, 0)

	if len(run.Skipped) != 1 || len(run.Findings) != 1 {
		t.Fatalf("skipped = %d, findings = %d, want one of each", len(run.Skipped), len(run.Findings))
	}
	skipped := summary.Skipped[0]
	if skipped.Declaration.Name != "func Audit" || skipped.Declaration.Line != 4 {
		t.Errorf("skipped declaration = %+v, want its verified identity and location", skipped.Declaration)
	}
	if skipped.Reason != "the vendor API is opaque" || skipped.Line != 3 {
		t.Errorf("skipped = %+v, want the developer's reason and the directive's line", skipped)
	}
	// An excluded declaration is counted nowhere: it is neither evaluated nor a
	// pass, and the sibling that was evaluated still passes on its own.
	if summary.Counts.Evaluated != 1 || summary.Counts.Within != 1 {
		t.Errorf("counts = %+v, want the sibling only", summary.Counts)
	}
	if summary.Outcome != complexityqa.OutcomePass {
		t.Errorf("outcome = %v, want %v for the proven sibling", summary.Outcome, complexityqa.OutcomePass)
	}
}

// TestAnEntirelyExemptSelectionEvaluatesNothing covers the case an exclusion must
// never turn into a pass: every unit excluded leaves nothing assessed, so the run
// is inconclusive whatever the budget says.
func TestAnEntirelyExemptSelectionEvaluatesNothing(t *testing.T) {
	declarations := []complexityqa.Declaration{
		{File: "demo.go", Line: 4, Name: "func Audit", Skip: complexityqa.Skip{Whole: true, Reason: "a reason"}},
		{
			File: "demo.go", Line: 12, Name: "func Save",
			Skip: complexityqa.Skip{
				Reason:   "a reason",
				Excluded: []complexityqa.Excluded{{Line: 14}},
			},
			// The declaration's one direct statement is the excluded one, so
			// nothing in it is assessed.
			Statements: []complexityqa.Statement{
				{Line: 14, Bound: unknown(), Reason: "the call is unsupported"},
			},
		},
	}
	for _, budget := range []complexityqa.Budget{selected(), {}} {
		summary := complexityqa.Aggregate(budget, complexityqa.Budgeted(budget, declarations), 0, 0)
		if summary.Outcome != complexityqa.OutcomeInconclusive {
			t.Errorf("budget %v: outcome = %v, want %v when nothing is assessed",
				budget.Kind, summary.Outcome, complexityqa.OutcomeInconclusive)
		}
	}
}

// TestAReasonIsRetainedWithoutABudget covers the bare inventory: an exclusion
// excludes budget evaluation only, so the reason and the location stay visible
// when no budget was selected and nothing was compared.
func TestAReasonIsRetainedWithoutABudget(t *testing.T) {
	run := complexityqa.Budgeted(complexityqa.Budget{}, []complexityqa.Declaration{
		{
			File: "demo.go", Line: 4, Name: "func Audit", Bound: constant(),
			Skip: complexityqa.Skip{Whole: true, Line: 3, Reason: "the vendor API is opaque"},
		},
	})
	summary := complexityqa.Aggregate(complexityqa.Budget{}, run, 0, 0)

	if len(summary.Skipped) != 1 {
		t.Fatalf("skipped = %d, want the exclusion inventoried", len(summary.Skipped))
	}
	if summary.Skipped[0].Reason != "the vendor API is opaque" {
		t.Errorf("reason = %q, want it retained without a budget", summary.Skipped[0].Reason)
	}
	if summary.Outcome != complexityqa.OutcomeInconclusive {
		t.Errorf("outcome = %v, want %v without a budget", summary.Outcome, complexityqa.OutcomeInconclusive)
	}
}

// TestAScopedCheckAssessesTheRemainingStatements covers statement granularity: the
// excluded statement is not compared, the rest are assessed from their own
// analysis results, the declaration's inclusive bound is kept as context, and a
// supported remainder passes the checked scope without certifying the declaration.
func TestAScopedCheckAssessesTheRemainingStatements(t *testing.T) {
	declaration := complexityqa.Declaration{
		File: "demo.go", Line: 3, Name: "func Save", Bound: unknown(),
		Skip: complexityqa.Skip{
			Line:     4,
			Reason:   "stable ordering is required by the export format",
			Excluded: []complexityqa.Excluded{{Line: 5}},
		},
		Statements: []complexityqa.Statement{
			// The caller supplies the whole direct statement list and marks the one a
			// directive names, so the narrowing rests on that marker and not on a
			// line the two lists share.
			marked(5, unknown(), "the call is unsupported"),
			statement(6, constant(), "the body performs only supported constant-time operations"),
		},
	}
	summary := complexityqa.Aggregate(selected(), complexityqa.Budgeted(selected(),
		[]complexityqa.Declaration{declaration}), 0, 0)

	if len(summary.Partial) != 1 || len(summary.Findings) != 0 {
		t.Fatalf("partial = %d, findings = %d, want the declaration scoped and not decided whole",
			len(summary.Partial), len(summary.Findings))
	}
	partial := summary.Partial[0]
	if len(partial.Excluded) != 1 || partial.Excluded[0].Line != 5 {
		t.Errorf("excluded = %+v, want the one marked statement", partial.Excluded)
	}
	if len(partial.Assessed) != 1 {
		t.Fatalf("assessed = %d, want only the unmarked statement", len(partial.Assessed))
	}
	// The original inclusive bound is context, and the scoped verdict is not a
	// statement about the declaration as a whole.
	if partial.Declaration.Bound.Expression != "" {
		t.Errorf("the declaration's own bound was replaced: %+v", partial.Declaration.Bound)
	}
	if partial.Assessed[0].Verdict != complexityqa.VerdictWithin {
		t.Errorf("verdict = %v, want the remaining statement within budget", partial.Assessed[0].Verdict)
	}
	if summary.Statements.Excluded != 1 || summary.Statements.Total != 1 || summary.Statements.Within != 1 {
		t.Errorf("statement counts = %+v, want one excluded and one assessed within", summary.Statements)
	}
	if summary.Counts.Evaluated != 0 {
		t.Errorf("counts = %+v, want no whole-declaration evaluation", summary.Counts)
	}
	if summary.Outcome != complexityqa.OutcomePass {
		t.Errorf("outcome = %v, want %v for the assessed scope", summary.Outcome, complexityqa.OutcomePass)
	}
}

// TestAScopedCheckFailsClosed covers the ways a scoped check must not pass: a
// second unsupported statement beside a supported one, a statement the analysis
// reported no result for, and a conditional bound.
func TestAScopedCheckFailsClosed(t *testing.T) {
	narrowed := func(statements ...complexityqa.Statement) []complexityqa.Declaration {
		return []complexityqa.Declaration{{
			File: "demo.go", Line: 3, Name: "func Save",
			Skip: complexityqa.Skip{
				Reason:   "a reason",
				Excluded: []complexityqa.Excluded{{Line: 5}},
			},
			Statements: statements,
		}}
	}
	cases := []struct {
		name       string
		statements []complexityqa.Statement
		want       complexityqa.Outcome
	}{
		{
			name:       "a second unsupported statement",
			statements: []complexityqa.Statement{statement(6, constant(), ""), statement(7, unknown(), "a loop")},
			want:       complexityqa.OutcomeInconclusive,
		},
		{
			name:       "a statement with no result",
			statements: []complexityqa.Statement{statement(6, constant(), ""), {Line: 7, Missing: true}},
			want:       complexityqa.OutcomeInconclusive,
		},
		{
			name:       "a conditional bound",
			statements: []complexityqa.Statement{statement(6, conditional(), "")},
			want:       complexityqa.OutcomeInconclusive,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			summary := complexityqa.Aggregate(selected(),
				complexityqa.Budgeted(selected(), narrowed(testCase.statements...)), 0, 0)
			if summary.Outcome != testCase.want {
				t.Errorf("outcome = %v, want %v", summary.Outcome, testCase.want)
			}
		})
	}

	// A scoped exceedance outranks everything else too. Real source produces one
	// through the CLI — an unskipped linear statement in a partially excluded
	// declaration — but the precedence rule is exercised here on a synthetic growth
	// fact, independently of analyzer coverage, exactly as the whole-declaration
	// comparator is.
	summary := complexityqa.Aggregate(selected(), complexityqa.Run{
		Partial: []complexityqa.Partial{{
			Assessed: []complexityqa.Assessed{{
				Line: 6, Verdict: complexityqa.VerdictOver,
				Fact: complexityqa.Fact{Growth: complexityqa.GrowthLinear, Established: true,
					Evidence: []string{"synthetic"}},
			}},
		}},
	}, 0, 0)
	if summary.Outcome != complexityqa.OutcomeNeedsImprovement {
		t.Errorf("outcome = %v, want %v for a scoped exceedance", summary.Outcome,
			complexityqa.OutcomeNeedsImprovement)
	}
	if summary.Statements.Over != 1 {
		t.Errorf("statement counts = %+v, want the exceedance counted", summary.Statements)
	}
}

// TestAScopedCheckNeedsABudget covers the scoped verdict's own precondition: with
// no budget selected nothing is compared, so a supported remainder proves nothing
// and the run stays inconclusive.
func TestAScopedCheckNeedsABudget(t *testing.T) {
	declarations := []complexityqa.Declaration{{
		File: "demo.go", Line: 3, Name: "func Save",
		Skip: complexityqa.Skip{Reason: "a reason", Excluded: []complexityqa.Excluded{{Line: 5}}},
		Statements: []complexityqa.Statement{
			statement(6, constant(), ""),
		},
	}}
	summary := complexityqa.Aggregate(complexityqa.Budget{},
		complexityqa.Budgeted(complexityqa.Budget{}, declarations), 0, 0)
	if summary.Outcome != complexityqa.OutcomeInconclusive {
		t.Errorf("outcome = %v, want %v without a budget", summary.Outcome, complexityqa.OutcomeInconclusive)
	}
	if summary.Statements.Total != 1 || summary.Statements.Within != 0 {
		t.Errorf("statement counts = %+v, want the statement inventoried and not decided", summary.Statements)
	}
}

// TestAnExclusionNeverGrantsWiderCoverage covers the guard against a missing or
// malformed exclusion read as a broader one: a declaration whose Skip names no
// statement is evaluated whole, and one whose excluded statement has no result of
// its own is still assessed rather than dropped.
func TestAnExclusionNeverGrantsWiderCoverage(t *testing.T) {
	// A Skip that excludes nothing is not an exclusion, so the declaration is
	// compared whole like any other.
	run := complexityqa.Budgeted(selected(), []complexityqa.Declaration{
		{File: "demo.go", Line: 4, Name: "func Answer", Bound: constant(), Skip: complexityqa.Skip{Reason: "x"}},
	})
	if len(run.Findings) != 1 || len(run.Skipped) != 0 || len(run.Partial) != 0 {
		t.Fatalf("run = %+v, want the declaration evaluated whole", run)
	}

	// A narrowed declaration whose statements were never supplied assesses nothing,
	// so its coverage is empty and the run cannot pass on it.
	summary := complexityqa.Aggregate(selected(), complexityqa.Budgeted(selected(),
		[]complexityqa.Declaration{{
			File: "demo.go", Line: 3, Name: "func Save",
			Skip: complexityqa.Skip{Reason: "a reason", Excluded: []complexityqa.Excluded{{Line: 5}}},
		}}), 0, 0)
	if summary.Outcome != complexityqa.OutcomeInconclusive {
		t.Errorf("outcome = %v, want %v for a scoped declaration with nothing assessed",
			summary.Outcome, complexityqa.OutcomeInconclusive)
	}
}
