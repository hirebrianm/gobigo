package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// The callers the normalized pair form admits. Each holds one + tree over the
// declaration's own two parameters with exactly one call of a modeled helper in
// it: the call over the second parameter, over the first, or the two parameters
// declared separately. The parameter names are not n, m, p or q, so the pair
// symbols the dimension picks are n and m in parameter order for every case.
const (
	normalizedJoinLast  = `func Join(id, suffix string) string { return id + "." + clean(suffix) }`
	normalizedJoinFirst = `func Join(id, suffix string) string { return clean(id) + "." + suffix }`
	normalizedSplitJoin = `func Join(id string, suffix string) string { return id + "." + clean(suffix) }`
)

// normalizedJoinExpectedAssumptions is the precondition list the normalized pair
// form carries: the pair form's own three, then exactly the two the helper's
// shape states. They are restated here rather than shared with the rules, so a
// change to the wording fails a test.
func normalizedJoinExpectedAssumptions(suffix bool) []string {
	assumptions := []string{
		"the concatenation completes successfully and its result is representable, so the bound covers a " +
			"successful build and no failure path",
		"the byte-copy cost model materializes the result with work linear in the number of bytes copied, and " +
			"claims no guarantee about Go allocation or run-time behavior",
		"the byte-copy model materializes the full result even when either input is empty",
	}
	if suffix {
		return append(assumptions, normalizeExpectedAssumptions()...)
	}
	return append(assumptions, normalizeDirectExpectedAssumptions()...)
}

// TestNormalizedJoinSumsBothInputs covers the two-input form with one call of a
// normalization helper this file models as a leaf: the declaration and its sole
// return each take the conditional Θ(1 + n + m) bound over both parameters' byte
// lengths in parameter order, under the pair form's assumptions plus exactly the
// helper's shape assumptions and fresh evidence.
//
// The proof accounts for the whole normalized entry length through the removed
// and remaining scans, keeps the helper's own result at most linear in it although
// a rune's UTF-8 width can change, and carries the raw input in full. The scanned
// bytes are stated in the normalized input's own symbol whichever side of the pair
// the helper holds, and never in the raw input's. It never claims the normalized
// bytes survive the helper, and the call earns no bound of its own: the helper
// keeps the classification it already had and the call and the tree stay unknown
// in isolation.
func TestNormalizedJoinSumsBothInputs(t *testing.T) {
	for _, tt := range []struct {
		name       string
		decls      []string
		suffix     bool
		raw        string
		normalized string
		closing    string
	}{
		{
			name:       "the suffix helper after the join",
			decls:      []string{normalizedJoinLast, forwardSuffixHelper},
			suffix:     true,
			raw:        "id",
			normalized: "suffix",
			closing:    `return id + "." + clean(suffix)`,
		},
		{
			name:       "the suffix helper before the join",
			decls:      []string{forwardSuffixHelper, normalizedJoinLast},
			suffix:     true,
			raw:        "id",
			normalized: "suffix",
			closing:    `return id + "." + clean(suffix)`,
		},
		{
			name:       "the direct helper after the join",
			decls:      []string{normalizedJoinLast, forwardDirectHelper},
			raw:        "id",
			normalized: "suffix",
			closing:    `return id + "." + clean(suffix)`,
		},
		{
			name:       "the direct helper before the join",
			decls:      []string{forwardDirectHelper, normalizedJoinLast},
			raw:        "id",
			normalized: "suffix",
			closing:    `return id + "." + clean(suffix)`,
		},
		{
			name:       "the parameters declared separately",
			decls:      []string{normalizedSplitJoin, forwardSuffixHelper},
			suffix:     true,
			raw:        "id",
			normalized: "suffix",
			closing:    `return id + "." + clean(suffix)`,
		},
		{
			name:       "the normalized input first",
			decls:      []string{normalizedJoinFirst, forwardDirectHelper},
			raw:        "suffix",
			normalized: "id",
			closing:    `return clean(id) + "." + suffix`,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := forwardPackage(tt.decls...)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			first := analysis.Dimension{Name: "id", Symbol: "n", Definition: "n = len(id) in bytes"}
			second := analysis.Dimension{Name: "suffix", Symbol: "m", Definition: "m = len(suffix) in bytes"}
			// The pair symbols the dimension picks in parameter order name id on n and
			// suffix on m, so the scanned bytes are stated in the normalized input's
			// own symbol whichever side of the pair the helper holds.
			symbols := map[string]string{first.Name: first.Symbol, second.Name: second.Symbol}
			scanned, other := symbols[tt.normalized], symbols[tt.raw]
			declaration := declarationOf(t, report, "Join")
			returned := wantResult(t, report, src, analysis.TargetStatement, tt.closing)
			for _, target := range []struct {
				label  string
				result analysis.Result
			}{{"declaration", declaration}, {"return", returned}} {
				want := "Θ(1 + n + m)/conditional"
				if got := describeBound(target.result); got != want {
					t.Errorf("%s: bound = %s, want %s\n  reason: %s",
						target.label, got, want, target.result.Reason)
					continue
				}
				if target.result.Time.Growth != analysis.GrowthSequentialRanges ||
					target.result.Time.Dimension != first || target.result.Time.InnerDimension != second {
					t.Errorf("%s: growth or dimensions = %v %+v %+v, want sequential %+v %+v",
						target.label, target.result.Time.Growth, target.result.Time.Dimension,
						target.result.Time.InnerDimension, first, second)
				}
				if !slices.Equal(target.result.Time.Assumptions, normalizedJoinExpectedAssumptions(tt.suffix)) {
					t.Errorf("%s: assumptions = %v, want the pair form's plus exactly the helper's modeled pair",
						target.label, target.result.Time.Assumptions)
				}
				if len(target.result.Time.Evidence) == 0 {
					t.Errorf("%s: supported bound carries no evidence", target.label)
				}
				if target.result.Space != nil || carriesAForeignFact(target.result) {
					t.Errorf("%s: unexpected space or foreign facts", target.label)
				}
				proof := target.result.Reason + " " + strings.Join(target.result.Time.Evidence, " ")
				for _, phrase := range []string{"source-fixed", "byte-copy", "matched from below",
					"empty input still pays", "removed plus remaining", "UTF-8 width", "at most linear",
					"no allocation promise", "earns no bound of its own"} {
					if !strings.Contains(proof, phrase) {
						t.Errorf("%s: the proof lacks %q:\n%s", target.label, phrase, proof)
					}
				}
				// The raw input is named where the tree holds it, so the full copy
				// carries it, and the proof never claims the normalized bytes survive
				// the helper the way a raw input's do.
				if !strings.Contains(proof, "the source holds "+tt.raw+" itself") {
					t.Errorf("%s: the proof does not name the raw input %q:\n%s", target.label, tt.raw, proof)
				}
				if strings.Contains(proof, "every byte of each input appears") {
					t.Errorf("%s: the proof claims every input byte reaches the result:\n%s", target.label, proof)
				}
				// The scanned bytes are stated in the normalized input's own symbol and
				// never in the raw input's, whichever side of the pair the helper holds.
				if !strings.Contains(proof, scanned+" is the normalized input's byte length on entry") {
					t.Errorf("%s: the proof does not state the scanned bytes in %q's symbol %q:\n%s",
						target.label, tt.normalized, scanned, proof)
				}
				if strings.Contains(proof, other+" is the normalized input's byte length on entry") {
					t.Errorf("%s: the proof states the scanned bytes in the raw input %q's symbol %q:\n%s",
						target.label, tt.raw, other, proof)
				}
				// The proof states exactly the shape its helper holds, so a join over
				// the direct helper never claims a suffix.
				if stated := strings.Contains(proof, "fixed suffix assignment"); stated != tt.suffix {
					t.Errorf("%s: the proof states the suffix shape = %v, want %v:\n%s",
						target.label, stated, tt.suffix, proof)
				}
			}
			if len(declaration.Time.Assumptions) > 0 && len(returned.Time.Assumptions) > 0 &&
				&declaration.Time.Assumptions[0] == &returned.Time.Assumptions[0] {
				t.Error("declaration and return share the assumption slice")
			}
			if len(declaration.Time.Evidence) > 0 && len(returned.Time.Evidence) > 0 &&
				&declaration.Time.Evidence[0] == &returned.Time.Evidence[0] {
				t.Error("declaration and return share the evidence slice")
			}
			// The helper keeps the classification it already had, and neither the
			// call nor the tree it sits in earns a bound of its own: the helper's
			// scans are charged once, inside the declaration and the return.
			helper := declarationOf(t, report, "clean")
			if got := describeBound(helper); got != "Θ(1 + n)/conditional" {
				t.Errorf("helper: bound = %s, want Θ(1 + n)/conditional\n  reason: %s",
					got, helper.Reason)
			}
			call := wantResult(t, report, src, analysis.TargetExpression, "clean("+tt.normalized+")")
			wantUnknown(t, call, "not a supported operation")
			tree := wantResult(t, report, src, analysis.TargetExpression,
				strings.TrimPrefix(tt.closing, "return "))
			if tree.Time.Supported() {
				t.Errorf("the + tree reports %s, want unknown\n  reason: %s",
					describeBound(tree), tree.Reason)
			}
		})
	}
}

// TestNormalizedJoinRefusesOtherCalls checks the fail-closed shapes inside an
// otherwise valid pair: only one direct call of a helper this file already
// models, over one bare parameter, earns the bound, and the other parameter must
// still appear raw. Every fixture is well typed, so the rule and not a type
// error is what refuses each shape, and each refusal is asserted by name so the
// supported helper in the same report is never claimed unknown.
func TestNormalizedJoinRefusesOtherCalls(t *testing.T) {
	for _, tt := range []struct {
		name   string
		caller string
		decls  []string
	}{
		{
			name:   "the helper holds another body",
			caller: normalizedJoinLast,
			decls:  []string{"func clean(s string) string { return st.ToLower(s) }"},
		},
		{
			// bracket is proved by the joining rule of one input, which is not the
			// normalization index, so the join still stays unknown.
			name:   "the callee is proved by another rule",
			caller: `func Join(id, suffix string) string { return id + "." + bracket(suffix) }`,
			decls: []string{`func bracket(s string) string { return "[" + s + "]" }`,
				forwardDirectHelper},
		},
		{
			name:   "the helper is a variable alias",
			caller: normalizedJoinLast,
			decls:  []string{`var clean = func(s string) string { return st.ToLower(st.TrimSpace(s)) }`},
		},
		{
			name:   "the chain goes through another helper",
			caller: `func Join(id, suffix string) string { return id + "." + middle(suffix) }`,
			decls:  []string{"func middle(s string) string { return clean(s) }", forwardDirectHelper},
		},
		{
			name:   "the argument is transformed",
			caller: `func Join(id, suffix string) string { return id + "." + clean(st.TrimSpace(suffix)) }`,
			decls:  []string{forwardSuffixHelper},
		},
		{
			name:   "the argument is another variable",
			caller: `func Join(id, suffix string) string { return id + "." + clean(other) }`,
			decls:  []string{"var other string", forwardSuffixHelper},
		},
		{
			name:   "the call is the package's own",
			caller: `func Join(id, suffix string) string { return id + "." + st.ToLower(suffix) }`,
			decls:  []string{forwardSuffixHelper},
		},
		{
			name:   "the tree holds two calls",
			caller: `func Join(id, suffix string) string { return clean(id) + "." + clean(suffix) }`,
			decls:  []string{forwardSuffixHelper},
		},
		{
			name:   "the other parameter never appears raw",
			caller: `func Join(id, suffix string) string { return clean(id) + "." }`,
			decls:  []string{forwardSuffixHelper},
		},
		{
			name:   "the one-input join holds a call",
			caller: `func Join(id string) string { return "[" + clean(id) + "]" }`,
			decls:  []string{forwardSuffixHelper},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := forwardPackage(append([]string{tt.caller}, tt.decls...)...)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("valid fixture is not well typed: %v", report.TypeErrors)
			}
			wantUnknown(t, declarationOf(t, report, "Join"), "is not a supported constant-time function")
		})
	}
}

// TestNormalizedJoinRefusesMalformed covers the two fixtures the checker
// rejects: a call the modeled helper cannot take. Both refuse the rule and keep
// the ordinary unknown of the declaration and the return it could not prove.
func TestNormalizedJoinRefusesMalformed(t *testing.T) {
	for _, tt := range []struct {
		name    string
		caller  string
		closing string
	}{
		{
			name:    "the call takes one argument too many",
			caller:  `func Join(id, suffix string) string { return id + "." + clean(id, suffix) }`,
			closing: `return id + "." + clean(id, suffix)`,
		},
		{
			name:    "the call spreads a slice into one string parameter",
			caller:  `func Join(id, suffix string) string { return id + "." + clean([]string{id}...) }`,
			closing: `return id + "." + clean([]string{id}...)`,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := forwardPackage(tt.caller, forwardSuffixHelper)
			report, _ := analyzeSource(t, src)
			if !report.IllTyped || len(report.TypeErrors) == 0 {
				t.Fatalf("the malformed fixture should be ill typed, but is not: %v", report.TypeErrors)
			}
			wantUnknown(t, declarationOf(t, report, "Join"), "is not a supported constant-time function")
			returned := wantResult(t, report, src, analysis.TargetStatement, tt.closing)
			if returned.Time.Supported() {
				t.Errorf("the return reports %s, want unknown\n  reason: %s",
					describeBound(returned), returned.Reason)
			}
		})
	}
}
