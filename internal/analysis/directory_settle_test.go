package analysis

import (
	"reflect"
	"slices"
	"testing"
)

// nilShadowBound is a supported conditional Θ(1) that rests on the nil-shadow
// assumption alone, the one shape the directory settlement promotes.
func nilShadowBound() Bound {
	return Bound{
		Kind:        Theta,
		Expression:  "1",
		Growth:      GrowthConstant,
		Certainty:   CertaintyConditional,
		Evidence:    []string{"the checker resolved nil to the predeclared identifier"},
		Assumptions: []string{nilShadowAssumption},
	}
}

// TestSettleNilShadowAssumption promotes the one shape the gate accepts and
// leaves every near miss exactly as it was: a bound without the Theta kind,
// without real evidence, without conditional certainty, with a growing
// expression or without the nil-shadow key is never promoted.
func TestSettleNilShadowAssumption(t *testing.T) {
	promoted := nilShadowBound()
	settleNilShadowAssumption(&promoted)
	if promoted.Certainty != CertaintyEstablished || len(promoted.Assumptions) != 0 ||
		!slices.Contains(promoted.Evidence, nilShadowSettledEvidence) {
		t.Fatalf("the gate refused a promotable bound: %+v", promoted)
	}
	for _, tc := range []struct {
		name   string
		mutate func(*Bound)
	}{
		{"unknown kind", func(b *Bound) { b.Kind = Unknown }},
		{"big-O kind", func(b *Bound) { b.Kind = BigO }},
		{"no evidence", func(b *Bound) { b.Evidence = nil }},
		{"blank evidence", func(b *Bound) { b.Evidence = []string{" "} }},
		{"unknown certainty", func(b *Bound) { b.Certainty = CertaintyUnknown }},
		{"already established", func(b *Bound) { b.Certainty = CertaintyEstablished }},
		{"growing expression", func(b *Bound) { b.Growth = GrowthLinear; b.Expression = "1 + n" }},
		{"another assumption only", func(b *Bound) { b.Assumptions = []string{"a storage precondition"} }},
	} {
		bound := nilShadowBound()
		tc.mutate(&bound)
		before := bound
		settleNilShadowAssumption(&bound)
		if !reflect.DeepEqual(before, bound) {
			t.Errorf("%s: the gate altered a bound it must refuse: %+v", tc.name, bound)
		}
	}
}
