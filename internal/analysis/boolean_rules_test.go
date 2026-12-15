package analysis

import "testing"

func TestConstantPerEvaluation(t *testing.T) {
	established := constant([]string{"fixed width"}, "scalar")
	mixed := conditionalConstant([]string{"length", "capacity"},
		[]string{lenShadowAssumption, capShadowAssumption}, "sizes")
	if !constantPerEvaluation(established) || !constantPerEvaluation(mixed) {
		t.Fatal("valid established or conditional cost was rejected")
	}

	unevidenced := established
	unevidenced.bound.Evidence = []string{"  "}
	loose := established
	loose.bound.Kind = BigO
	growing := established
	growing.bound.Growth = GrowthLinear
	growing.bound.Expression = "1 + n"
	growing.bound.Dimension = Dimension{Name: "n", Symbol: "n", Definition: "n = len(xs)"}
	hiddenInside := established
	hiddenInside.assumptions = []string{lenShadowAssumption}
	hiddenOutside := established
	hiddenOutside.bound.Assumptions = []string{lenShadowAssumption}
	unstated := classification{bound: mixed.bound}
	empty := established
	empty.bound.Certainty = CertaintyConditional
	disagreeing := mixed
	disagreeing.bound.Assumptions = []string{lenShadowAssumption, capShadowAssumption}
	uncertain := mixed
	uncertain.bound.Certainty = CertaintyUnknown

	for name, class := range map[string]classification{
		"a bound with blank evidence":                  unevidenced,
		"a bound that is not tight":                    loose,
		"a bound that grows with an input":             growing,
		"an established bound hiding one internally":   hiddenInside,
		"an established bound reporting one":           hiddenOutside,
		"conditional with no assumptions":              empty,
		"conditional with no internal assumptions":     unstated,
		"a conditional bound whose two lists disagree": disagreeing,
		"a bound of no settled certainty":              uncertain,
	} {
		if constantPerEvaluation(class) {
			t.Errorf("%s was accepted as a short-circuit operand's cost", name)
		}
	}
}
