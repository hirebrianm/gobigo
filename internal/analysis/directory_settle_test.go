package analysis

import (
	"reflect"
	"slices"
	"testing"
)

// settledEvidence restates the settled wording for one predeclared name, so a
// change to the production wording fails a test.
func settledEvidence(name string) string {
	return "every active non-test Go file of the directory was checked together, " +
		"so no unchecked file can shadow the predeclared " + name + " in this build context"
}

// nilSettledKeys is the settled key map the directory gate leaves when the len,
// cap, min and max names are not kept free of an alias and a binding: the nil
// key alone.
func nilSettledKeys() map[string]string {
	return map[string]string{nilShadowAssumption: settledEvidence("nil")}
}

// fullSettledKeys is the settled key map for a checked set that also keeps len,
// cap, min and max free of an alias and a binding.
func fullSettledKeys() map[string]string {
	keys := nilSettledKeys()
	keys[lenShadowAssumption] = settledEvidence("len")
	keys[lenNamedShadowAssumption] = settledEvidence("len")
	keys[capShadowAssumption] = settledEvidence("cap")
	keys[minShadowAssumption] = settledEvidence("min")
	keys[maxShadowAssumption] = settledEvidence("max")
	return keys
}

// withoutMaxKeys is fullSettledKeys with the max key refused, as a binding of
// the name max leaves it.
func withoutMaxKeys() map[string]string {
	keys := fullSettledKeys()
	delete(keys, maxShadowAssumption)
	return keys
}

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

// descriptorBound is the same shape over built-in descriptor reads, resting on
// the stated assumption keys alone.
func descriptorBound(assumptions ...string) Bound {
	return Bound{
		Kind:        Theta,
		Expression:  "1",
		Growth:      GrowthConstant,
		Certainty:   CertaintyConditional,
		Evidence:    []string{"len resolved to the predeclared built-in by the checker"},
		Assumptions: assumptions,
	}
}

// TestSettleActiveSetAssumption promotes the one shape the gate accepts and
// leaves every near miss exactly as it was: a bound without the Theta kind,
// without real evidence, without conditional certainty, with a growing
// expression, without a settled key, or with a name key the gate refuses is
// never promoted.
func TestSettleActiveSetAssumption(t *testing.T) {
	promoted := nilShadowBound()
	settleActiveSetAssumption(&promoted, nilSettledKeys())
	if promoted.Certainty != CertaintyEstablished || len(promoted.Assumptions) != 0 ||
		!slices.Contains(promoted.Evidence, settledEvidence("nil")) {
		t.Fatalf("the gate refused a promotable bound: %+v", promoted)
	}
	for _, tc := range []struct {
		name    string
		bound   Bound
		settled map[string]string
		mutate  func(*Bound)
	}{
		{"unknown kind", nilShadowBound(), nilSettledKeys(),
			func(b *Bound) { b.Kind = Unknown }},
		{"big-O kind", nilShadowBound(), nilSettledKeys(),
			func(b *Bound) { b.Kind = BigO }},
		{"no evidence", nilShadowBound(), nilSettledKeys(),
			func(b *Bound) { b.Evidence = nil }},
		{"blank evidence", nilShadowBound(), nilSettledKeys(),
			func(b *Bound) { b.Evidence = []string{" "} }},
		{"unknown certainty", nilShadowBound(), nilSettledKeys(),
			func(b *Bound) { b.Certainty = CertaintyUnknown }},
		{"already established", nilShadowBound(), nilSettledKeys(),
			func(b *Bound) { b.Certainty = CertaintyEstablished }},
		{"growing expression", nilShadowBound(), nilSettledKeys(),
			func(b *Bound) { b.Growth = GrowthLinear; b.Expression = "1 + n" }},
		{"another assumption only", nilShadowBound(), nilSettledKeys(),
			func(b *Bound) { b.Assumptions = []string{"a storage precondition"} }},
		{"len key beside a closed name gate", descriptorBound(lenShadowAssumption), nilSettledKeys(), nil},
		{"named len key beside a closed name gate", descriptorBound(lenNamedShadowAssumption), nilSettledKeys(), nil},
		{"cap key beside a closed name gate", descriptorBound(capShadowAssumption), nilSettledKeys(), nil},
		{"min key beside a closed name gate", descriptorBound(minShadowAssumption), nilSettledKeys(), nil},
		{"max key beside a closed name gate", descriptorBound(maxShadowAssumption), nilSettledKeys(), nil},
	} {
		bound := tc.bound
		if tc.mutate != nil {
			tc.mutate(&bound)
		}
		before := bound
		settleActiveSetAssumption(&bound, tc.settled)
		if !reflect.DeepEqual(before, bound) {
			t.Errorf("%s: the gate altered a bound it must refuse: %+v", tc.name, bound)
		}
	}
}

// TestSettleActiveSetAssumptionPromotesDescriptorReads covers the descriptor
// and selection shapes the full settlement promotes and the mixed shapes it
// keeps partly conditional: a slice or string length read, a capacity read and
// a pair of selections each become established with the evidence naming their
// built-in, a nil+len bound becomes established with both facts, a map read
// keeps its entry-count assumption, and a bound beside a refused name keeps the
// refused key. An established bound never keeps an assumption, so it never
// states that it still depends on a shadow.
func TestSettleActiveSetAssumptionPromotesDescriptorReads(t *testing.T) {
	for _, tc := range []struct {
		name        string
		assumptions []string
		settled     map[string]string
		certainty   Certainty
		rest        []string
		evidence    []string
	}{
		{
			name:        "slice length read",
			assumptions: []string{lenShadowAssumption},
			settled:     fullSettledKeys(),
			certainty:   CertaintyEstablished,
			evidence:    []string{settledEvidence("len")},
		},
		{
			name:        "string length read",
			assumptions: []string{lenNamedShadowAssumption},
			settled:     fullSettledKeys(),
			certainty:   CertaintyEstablished,
			evidence:    []string{settledEvidence("len")},
		},
		{
			name:        "capacity read",
			assumptions: []string{capShadowAssumption},
			settled:     fullSettledKeys(),
			certainty:   CertaintyEstablished,
			evidence:    []string{settledEvidence("cap")},
		},
		{
			name:        "min selection",
			assumptions: []string{minShadowAssumption},
			settled:     fullSettledKeys(),
			certainty:   CertaintyEstablished,
			evidence:    []string{settledEvidence("min")},
		},
		{
			name:        "nested selections",
			assumptions: []string{lenNamedShadowAssumption, minShadowAssumption, maxShadowAssumption},
			settled:     fullSettledKeys(),
			certainty:   CertaintyEstablished,
			evidence: []string{settledEvidence("len"), settledEvidence("min"),
				settledEvidence("max")},
		},
		{
			name:        "nil and length reads together",
			assumptions: []string{nilShadowAssumption, lenNamedShadowAssumption},
			settled:     fullSettledKeys(),
			certainty:   CertaintyEstablished,
			evidence:    []string{settledEvidence("nil"), settledEvidence("len")},
		},
		{
			name:        "map read keeps its entry-count assumption",
			assumptions: []string{lenNamedShadowAssumption, mapEntryCountAssumption},
			settled:     fullSettledKeys(),
			certainty:   CertaintyConditional,
			rest:        []string{mapEntryCountAssumption},
			evidence:    []string{settledEvidence("len")},
		},
		{
			name:        "length read beside a refused name keeps its key",
			assumptions: []string{nilShadowAssumption, lenNamedShadowAssumption},
			settled:     nilSettledKeys(),
			certainty:   CertaintyConditional,
			rest:        []string{lenNamedShadowAssumption},
			evidence:    []string{settledEvidence("nil")},
		},
		{
			name:        "selections beside a refused max keep only that key",
			assumptions: []string{minShadowAssumption, maxShadowAssumption},
			settled:     withoutMaxKeys(),
			certainty:   CertaintyConditional,
			rest:        []string{maxShadowAssumption},
			evidence:    []string{settledEvidence("min")},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bound := descriptorBound(tc.assumptions...)
			settleActiveSetAssumption(&bound, tc.settled)
			if bound.Certainty != tc.certainty {
				t.Fatalf("certainty = %v, want %v: %+v", bound.Certainty, tc.certainty, bound)
			}
			if !slices.Equal(bound.Assumptions, tc.rest) {
				t.Errorf("assumptions = %q, want %q", bound.Assumptions, tc.rest)
			}
			for _, want := range tc.evidence {
				if !slices.Contains(bound.Evidence, want) {
					t.Errorf("evidence %q lacks %q", bound.Evidence, want)
				}
			}
			if tc.certainty == CertaintyEstablished && len(bound.Assumptions) != 0 {
				t.Errorf("an established bound keeps assumptions: %q", bound.Assumptions)
			}
		})
	}
}
