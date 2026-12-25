package analysis_test

import (
	"math"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// countPositive is the reference shape: one conditional increment inside one slice
// range, with the counter declared before the loop.
const countPositive = `package demo

func CountPositive(values []int) int {
	count := 0
	for _, v := range values {
		if v > 0 {
			count++
		}
	}
	return count
}
`

// TestConditionalIncrementIsProved covers the reference shape end to end.
//
// The range and the declaration keep the ordinary proved form, the block keeps its own
// Θ(1), and the two figures that the data decides are stated only as cumulative records:
// the block is evaluated exactly n times for Θ(n), and the guarded increment runs a span
// of 0 to n for an upper bound of O(n). The condition expression carries no record of
// its own, because the block already reports that count.
//
// The span is the whole of the data dependence. An empty input evaluates the block not
// at all and runs the increment not at all, an all-positive input runs it n times, and a
// mixed input lands somewhere inside the span, so no input needs an assumption the file
// could not settle and every proved figure is unconditional.
func TestConditionalIncrementIsProved(t *testing.T) {
	report, _ := analyzeSource(t, countPositive)
	const symbol = "n"
	const definition = "n = len(values)"

	loop := resultAt(t, report, countPositive, "for _, v := range values {")
	if !loop.Supported() || loop.Time.Growth != analysis.GrowthLinear || loop.Time.Expression != "1 + n" {
		t.Fatalf("the range states %s, want the proved linear bound", describeBound(loop))
	}
	if got := loop.Time.Dimension.Definition; got != definition {
		t.Errorf("the range's size is %q, want %q", got, definition)
	}
	if loop.Trips == nil {
		t.Fatal("the range states no count of its own")
	}
	if loop.Trips.Scope != "per entry into this loop" ||
		loop.Trips.Certainty != analysis.CertaintyEstablished ||
		loop.Trips.Dimension != loop.Time.Dimension {
		t.Errorf("the range states the wrong count of its own: %+v", loop.Trips)
	}
	if len(loop.Trips.Evidence) == 0 {
		t.Error("the range's count carries no evidence")
	}

	declaration := resultAt(t, report, countPositive, "func CountPositive")
	if !declaration.Supported() || declaration.Time.Expression != "1 + n" {
		t.Errorf("the declaration states %s, want the lifted bound", describeBound(declaration))
	}

	block := resultAt(t, report, countPositive, "if v > 0 {")
	if !block.Supported() || block.Time.Growth != analysis.GrowthConstant || block.Time.Expression != "1" {
		t.Errorf("the block states %s, want its own Θ(1)", describeBound(block))
	}
	if block.Cumulative == nil {
		t.Fatal("the block carries no cumulative record")
	}
	checkConditionalRecord(t, block.Cumulative, analysis.CumulativeConditional, analysis.Theta, symbol,
		symbol, loop)

	increment := resultAt(t, report, countPositive, "count++")
	if !increment.Supported() || increment.Time.Expression != "1" {
		t.Errorf("the increment states %s, want its own Θ(1)", describeBound(increment))
	}
	if increment.Cumulative == nil {
		t.Fatal("the increment carries no cumulative record")
	}
	// The relation is the typed one and the expression is only the symbol, so a
	// consumer reads an upper bound without ever parsing a rendered "O(".
	checkConditionalRecord(t, increment.Cumulative, analysis.CumulativeRange, analysis.BigO, symbol,
		"0 to "+symbol, loop)

	// The condition is one expression and not a second target: the block already
	// reports how often it was evaluated.
	condition := resultAt(t, report, countPositive, "v > 0")
	if condition.Cumulative != nil {
		t.Errorf("the condition carries a cumulative record: %+v", *condition.Cumulative)
	}

	records := 0
	for _, result := range report.Results {
		if result.Cumulative == nil {
			continue
		}
		records++
		if len(result.Time.Assumptions) > 0 {
			t.Errorf("%s line %d lists an assumption: %v", result.Kind,
				result.Target.Range.Start.Line, result.Time.Assumptions)
		}
		// A cumulative figure is never a Bound, so the only relation a budget could
		// ever read is the proved Θ(1 + n), and never the O(n) the data leaves open.
		if result.Time.Kind == analysis.BigO {
			t.Errorf("%s line %d states an upper bound as its time", result.Kind,
				result.Target.Range.Start.Line)
		}
	}
	if records != 2 {
		t.Errorf("%d results carry a cumulative record, want the block and the increment", records)
	}
}

// countKeyed is the reference shape with a key-only header, so the guard reads one
// element of the parameter at the loop's own fresh key instead of a value the header
// binds.
const countKeyed = `package demo

func CountPositive(xs []int) int {
	c := 0
	for i := range xs {
		if xs[i] > 0 {
			c += 1
		}
	}
	return c
}
`

// TestConditionalKeyedCountIsProved covers the key-only header end to end.
//
// The guard reads one element of the parameter at the header's own fresh key, and the
// proof is the same one the value form earns: the range and the declaration keep the
// proved Θ(1 + n), the block states its exact Θ(n) evaluations, and the update keeps the
// 0 to n span under O(n). The loop's own count additionally states why that read is in
// bounds, because a key the body could move would put the access out of reach.
//
// Both the ordinary and mirrored guards state the same figures, so they are checked
// together in one table to avoid duplicating the assertions.
func TestConditionalKeyedCountIsProved(t *testing.T) {
	for _, guard := range []string{"if xs[i] > 0 {", "if 0 < xs[i] {"} {
		src := strings.Replace(countKeyed, "if xs[i] > 0 {", guard, 1)
		report, _ := analyzeSource(t, src)
		loop := resultAt(t, report, src, "for i := range xs {")
		if !loop.Supported() || loop.Time.Expression != "1 + n" {
			t.Fatalf("the range states %s, want the proved linear bound", describeBound(loop))
		}
		if loop.Time.Growth != analysis.GrowthLinear || loop.Time.Certainty != analysis.CertaintyEstablished {
			t.Errorf("the range states %s with %d assumptions, want an established linear bound",
				describeBound(loop), len(loop.Time.Assumptions))
		}
		if got := loop.Time.Dimension.Definition; got != "n = len(xs)" {
			t.Errorf("the range's size is %q, want %q", got, "n = len(xs)")
		}
		if loop.Trips == nil {
			t.Fatal("the range states no count of its own")
		}
		var namesKey bool
		for _, clause := range loop.Trips.Evidence {
			if strings.Contains(clause, "range key") {
				namesKey = true
			}
		}
		if !namesKey {
			t.Errorf("the range's count never names the keyed read: %v", loop.Trips.Evidence)
		}
		if declaration := resultAt(t, report, src, "func CountPositive"); !declaration.Supported() ||
			declaration.Time.Expression != "1 + n" || declaration.Time.Certainty != analysis.CertaintyEstablished {
			t.Errorf("the declaration states %s, want the lifted established bound", describeBound(declaration))
		}
		block := resultAt(t, report, src, guard)
		if !block.Supported() || block.Time.Expression != "1" {
			t.Errorf("the block states %s, want its own Θ(1)", describeBound(block))
		}
		if block.Cumulative == nil {
			t.Fatal("the block carries no cumulative record")
		}
		checkConditionalRecord(t, block.Cumulative, analysis.CumulativeConditional, analysis.Theta, "n", "n", loop)
		update := resultAt(t, report, src, "c += 1")
		if update.Cumulative == nil {
			t.Fatal("the update carries no cumulative record")
		}
		checkConditionalRecord(t, update.Cumulative, analysis.CumulativeRange, analysis.BigO, "n", "0 to n", loop)
		// The condition is one expression and not a second target: the block above
		// already reports how often it was evaluated.
		condition := strings.TrimSuffix(strings.TrimPrefix(guard, "if "), " {")
		if found := resultAt(t, report, src, condition); found.Cumulative != nil {
			t.Errorf("the condition carries a cumulative record: %+v", *found.Cumulative)
		}
	}
}

// TestConditionalKeyedFiguresMatchRealExecutions ties both proved figures to a real run
// of the same body over nil, empty, all-positive and mixed input.
//
// The reads are the guard's element accesses, and every input reads exactly one per
// element, so nil and empty read not at all and the proved Θ(n) evaluations are zero
// there as well. The increments land inside the proved 0 to n span for every input.
func TestConditionalKeyedFiguresMatchRealExecutions(t *testing.T) {
	cases := []struct {
		name       string
		xs         []int
		reads      int
		increments int
	}{
		{"nil", nil, 0, 0},
		{"empty", []int{}, 0, 0},
		{"all positive", []int{2, 4, 6}, 3, 3},
		{"mixed", []int{-2, 0, 5, 1, -7}, 5, 2},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			reads, increments, counter := countKeyedFigures(testCase.xs)
			if reads != testCase.reads || reads != len(testCase.xs) {
				t.Errorf("%d reads, want the %d the fixture states and the length it holds",
					reads, testCase.reads)
			}
			if increments != testCase.increments || counter != increments {
				t.Errorf("%d increments and a counter of %d, want the %d the fixture states",
					increments, counter, testCase.increments)
			}
			if increments < 0 || increments > len(testCase.xs) {
				t.Errorf("%d increments fall outside the span 0 to %d", increments, len(testCase.xs))
			}
		})
	}
}

// countAboveValue and countAboveKeyed are the reference shape with the guard taken
// against a signed integer parameter of the enclosing declaration instead of the literal
// zero, one per header. The rows of the table below each move one thing at a time — the
// header, the side the threshold sits on, or the spelling of the signed types — and
// every row earns the same three figures the literal-zero rows earn, because which
// elements satisfy the condition is exactly what neither figure claims.
const (
	countAboveValue = `package demo

func CountAbove(values []int, limit int) int {
	count := 0
	for _, v := range values {
		if v > limit {
			count++
		}
	}
	return count
}
`
	countAboveKeyed = `package demo

func CountAbove(xs []int, limit int) int {
	c := 0
	for i := range xs {
		if xs[i] > limit {
			c += 1
		}
	}
	return c
}
`
	// namedThreshold writes the same guard over a named element type and a named
	// threshold type. Turning the declaration into an alias of int leaves the
	// fixture otherwise untouched, which is how the second row shows the proof
	// resting on the resolved type rather than on the spelling.
	namedThreshold = `package demo

type Rank int

func CountAbove(xs []Rank, limit Rank) int {
	c := 0
	for i := range xs {
		if xs[i] > limit {
			c += 1
		}
	}
	return c
}
`
)

// TestConditionalAcceptsAParameterThreshold covers a guard taken against a signed
// integer parameter of the enclosing declaration, in both headers, on both sides of the
// comparison, and over named and aliased signed types.
//
// The range keeps its proved Θ(1 + n) and its exact count, the block keeps its own
// Θ(1) and its exact Θ(n) evaluations, and the guarded update keeps its 0 to n span
// under O(n). Nothing about the threshold's value enters any of them: the parameter is
// matched as the declaration's own object, read as an ordinary variable each time, and
// never assumed to hold any particular figure before the loop or inside it.
func TestConditionalAcceptsAParameterThreshold(t *testing.T) {
	cases := []struct {
		name      string
		src       string
		loop      string
		guard     string
		increment string
	}{
		{"value header", countAboveValue, "for _, v := range values {", "if v > limit {", "count++"},
		{"value header, threshold first", strings.Replace(countAboveValue, "v > limit", "limit < v", 1),
			"for _, v := range values {", "if limit < v {", "count++"},
		{"keyed header", countAboveKeyed, "for i := range xs {", "if xs[i] > limit {", "c += 1"},
		{"keyed header, threshold first", strings.Replace(countAboveKeyed, "xs[i] > limit", "limit < xs[i]", 1),
			"for i := range xs {", "if limit < xs[i] {", "c += 1"},
		{"a named element and threshold", namedThreshold, "for i := range xs {", "if xs[i] > limit {", "c += 1"},
		{"aliased element and threshold", strings.Replace(namedThreshold, "type Rank int", "type Rank = int", 1),
			"for i := range xs {", "if xs[i] > limit {", "c += 1"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			if report.IllTyped {
				t.Fatalf("fixture is not well typed: %v", report.TypeErrors)
			}
			const symbol = "n"
			loop := resultAt(t, report, testCase.src, testCase.loop)
			if !loop.Supported() || loop.Time.Expression != "1 + "+symbol {
				t.Fatalf("the range states %s, want the proved linear bound", describeBound(loop))
			}
			if loop.Trips == nil || loop.Trips.Certainty != analysis.CertaintyEstablished {
				t.Errorf("the range states no established count of its own: %+v", loop.Trips)
			}
			block := resultAt(t, report, testCase.src, testCase.guard)
			if !block.Supported() || block.Time.Expression != "1" {
				t.Errorf("the block states %s, want its own Θ(1)", describeBound(block))
			}
			if block.Cumulative == nil {
				t.Fatal("the block carries no cumulative record")
			}
			checkConditionalRecord(t, block.Cumulative, analysis.CumulativeConditional, analysis.Theta,
				symbol, symbol, loop)
			update := resultAt(t, report, testCase.src, testCase.increment)
			if !update.Supported() || update.Time.Expression != "1" {
				t.Errorf("the update states %s, want its own Θ(1)", describeBound(update))
			}
			if update.Cumulative == nil {
				t.Fatal("the update carries no cumulative record")
			}
			checkConditionalRecord(t, update.Cumulative, analysis.CumulativeRange, analysis.BigO,
				symbol, "0 to "+symbol, loop)
			if declaration := resultAt(t, report, testCase.src, "func CountAbove"); !declaration.Supported() ||
				declaration.Time.Expression != "1 + "+symbol {
				t.Errorf("the declaration states %s, want the lifted bound", describeBound(declaration))
			}
		})
	}
}

// TestConditionalEvidenceNamesTheThreshold checks that the guard's evidence says what the
// guard compares against. Both zero forms keep the wording the rule has always stated and
// the parameter form names the enclosing declaration's parameter, in either header, so a
// reader is never told a parameter was the literal zero.
func TestConditionalEvidenceNamesTheThreshold(t *testing.T) {
	cases := []struct {
		name  string
		src   string
		guard string
		want  string
	}{
		{"value header, zero", countPositive, "if v > 0 {", "with zero"},
		{"keyed header, zero", countKeyed, "if xs[i] > 0 {", "with the literal zero"},
		{"value header, parameter", countAboveValue, "if v > limit {",
			"with a signed integer parameter of the enclosing declaration"},
		{"keyed header, parameter", countAboveKeyed, "if xs[i] > limit {",
			"with a signed integer parameter of the enclosing declaration"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			block := resultAt(t, report, testCase.src, testCase.guard)
			if !block.Supported() {
				t.Fatalf("the block states %s, want it supported", describeBound(block))
			}
			found := false
			for _, clause := range block.Time.Evidence {
				if !strings.HasPrefix(clause, "the condition compares ") {
					continue
				}
				found = true
				if !strings.HasSuffix(clause, testCase.want) {
					t.Errorf("evidence clause %q does not end %q", clause, testCase.want)
				}
			}
			if !found {
				t.Error("the block's evidence never names what the condition compares")
			}
		})
	}
}

// TestConditionalRefusesAnUnidentifiedThreshold covers what may not stand in for the
// threshold. Each fixture is valid Go with nothing for the checker to report, so every
// refusal is the rule's alone, and each leaves the file with no growing bound and no
// cumulative record.
func TestConditionalRefusesAnUnidentifiedThreshold(t *testing.T) {
	cases := map[string]string{
		// The parameter is matched by the checker's own object, never by name, so a
		// range variable that shares the threshold's name is not that parameter.
		"a threshold the range key shadows":              "func CountAbove(xs []int, limit int) int { c := 0; for limit := range xs { if xs[limit] > limit { c += 1 } }; return c }",
		"a local variable standing in for the threshold": "func CountAbove(xs []int) int { c := 0; limit := 0; for i := range xs { if xs[i] > limit { c += 1 } }; return c }",
		"a package variable standing in for the threshold": "var limit int\n\n" +
			"func CountAbove(xs []int) int { c := 0; for i := range xs { if xs[i] > limit { c += 1 } }; return c }",
		"an expression as the threshold": "func CountAbove(xs []int, limit int) int { c := 0; for i := range xs { if xs[i] > limit+1 { c += 1 } }; return c }",
		"a call as the threshold": "func CountAbove(xs []int) int { c := 0; for i := range xs { if xs[i] > threshold() { c += 1 } }; return c }\n\n" +
			"func threshold() int { return 0 }",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, "package demo\n\n"+src)
			if report.IllTyped {
				t.Fatalf("refusal fixture is not well typed: %v", report.TypeErrors)
			}
			checkUnproved(t, report)
		})
	}
}

// countKeyedFigures runs the keyed body for real with its two counts made visible, so a
// proved figure can be checked against an execution and not only against the analysis
// that produced it.
func countKeyedFigures(xs []int) (reads, increments, counter int) {
	for i := range xs {
		reads++
		if xs[i] > 0 {
			counter++
			increments++
		}
	}
	return reads, increments, counter
}

// TestConditionalAcceptsEveryComparison covers the six operators the rule admits, each
// stated with the same figures the reference shape states, with the literal zero on
// either side of the comparison, and the refusals that keep the either-side zero honest.
//
// The comparison only decides which elements satisfy the condition, and neither figure
// depends on which those are: whichever side the zero sits on, every element is compared
// once at constant cost and the guarded increment runs zero or one times per element, so
// all twelve positive shapes earn the same two records. The refusals each move one operand
// away from the rule and leave the file with no growing bound and no cumulative record.
func TestConditionalAcceptsEveryComparison(t *testing.T) {
	orders := []struct {
		name  string
		build func(operator string) string
	}{
		{"value first", func(operator string) string { return "if v " + operator + " 0 {" }},
		{"zero first", func(operator string) string { return "if 0 " + operator + " v {" }},
	}
	for _, order := range orders {
		for _, operator := range []string{">", ">=", "<", "<=", "==", "!="} {
			condition := order.build(operator)
			t.Run(order.name+" "+operator, func(t *testing.T) {
				src := strings.Replace(countPositive, "if v > 0 {", condition, 1)
				report, _ := analyzeSource(t, src)
				loop := resultAt(t, report, src, "for _, v := range values {")
				if !loop.Supported() || loop.Time.Expression != "1 + n" {
					t.Fatalf("the range states %s, want the proved linear bound", describeBound(loop))
				}
				block := resultAt(t, report, src, condition)
				if block.Cumulative == nil {
					t.Fatal("the block carries no cumulative record")
				}
				checkConditionalRecord(t, block.Cumulative, analysis.CumulativeConditional, analysis.Theta, "n", "n", loop)
				increment := resultAt(t, report, src, "count++")
				if increment.Cumulative == nil {
					t.Fatal("the increment carries no cumulative record")
				}
				checkConditionalRecord(t, increment.Cumulative, analysis.CumulativeRange, analysis.BigO, "n", "0 to n", loop)
			})
		}
	}

	// The zero's side decides which operand must be the range value, not what the
	// rule accepts, so every refusal still refuses: the operand across from the zero
	// must be the range value itself, of a signed element type, and the zero must be
	// the literal 0 rather than a variable standing in for it or a different number.
	// Every fixture is valid Go with the checker reporting nothing, so each refusal
	// is the rule's alone and not a type error's.
	refusals := map[string]string{
		"an index operand compared with the zero on the left": `package demo

func CountPositive(values []int) int {
	count := 0
	for i := range values {
		if 0 < i {
			count++
		}
	}
	return count
}
`,
		"a computed operand that mentions the value but is not the identifier itself": `package demo

func CountPositive(values []int) int {
	count := 0
	for _, v := range values {
		if 0 < v + 0 {
			count++
		}
	}
	return count
}
`,
		"an unsigned element compared with the zero on the left": `package demo

func CountPositive(values []uint) int {
	count := 0
	for _, v := range values {
		if 0 > v {
			count++
		}
	}
	return count
}
`,
		"a variable standing in for the zero": `package demo

func CountPositive(values []int) int {
	count := 0
	limit := 0
	for _, v := range values {
		if limit < v {
			count++
		}
	}
	return count
}
`,
		"a nonzero threshold on the left": `package demo

func CountPositive(values []int) int {
	count := 0
	for _, v := range values {
		if 1 < v {
			count++
		}
	}
	return count
}
`,
	}
	for name, src := range refusals {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("refusal fixture is not well typed: %v", report.TypeErrors)
			}
			checkUnproved(t, report)
		})
	}
}

// TestConditionalAcceptsEveryIncrementForm covers the four one-step forms the rule
// admits for the guarded increment, each with the same figures the reference shape
// states, including a bare var declaration and a mirrored comparison.
//
// Every form advances the counter by exactly one, so all seven earn the same three
// figures: the range's Θ(1 + n), the block's exact Θ(n) evaluations and the update's
// 0 to n span under O(n). Nothing else about the shape moves between them, so a form
// that earned fewer figures would be a step the rule misreads rather than a different
// proof. The steps that are not one-step are refused elsewhere.
func TestConditionalAcceptsEveryIncrementForm(t *testing.T) {
	forms := []struct {
		name      string
		increment string
		decl      string
		condition string
	}{
		{"post-increment", "count++", "count := 0", "if v > 0 {"},
		{"add-assign", "count += 1", "count := 0", "if v > 0 {"},
		{"assign-add", "count = count + 1", "count := 0", "if v > 0 {"},
		{"mirrored-add", "count = 1 + count", "count := 0", "if v > 0 {"},
		{"bare-var-add", "count += 1", "var count int", "if v > 0 {"},
		{"bare-var-post", "count++", "var count int", "if v > 0 {"},
		{"mirrored-comparison", "count += 1", "count := 0", "if 0 < v {"},
	}
	for _, form := range forms {
		t.Run(form.name, func(t *testing.T) {
			src := strings.Replace(countPositive, "count := 0", form.decl, 1)
			src = strings.Replace(src, "count++", form.increment, 1)
			src = strings.Replace(src, "if v > 0 {", form.condition, 1)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("fixture is not well typed: %v", report.TypeErrors)
			}
			const symbol = "n"
			loop := resultAt(t, report, src, "for _, v := range values {")
			if !loop.Supported() || loop.Time.Expression != "1 + n" {
				t.Fatalf("the range states %s, want the proved linear bound", describeBound(loop))
			}
			block := resultAt(t, report, src, form.condition)
			if !block.Supported() || block.Time.Expression != "1" {
				t.Errorf("the block states %s, want its own Θ(1)", describeBound(block))
			}
			if block.Cumulative == nil {
				t.Fatal("the block carries no cumulative record")
			}
			checkConditionalRecord(t, block.Cumulative, analysis.CumulativeConditional, analysis.Theta,
				symbol, symbol, loop)
			update := resultAt(t, report, src, form.increment)
			if !update.Supported() || update.Time.Expression != "1" {
				t.Errorf("the update states %s, want its own Θ(1)", describeBound(update))
			}
			if update.Cumulative == nil {
				t.Fatal("the update carries no cumulative record")
			}
			checkConditionalRecord(t, update.Cumulative, analysis.CumulativeRange, analysis.BigO,
				symbol, "0 to "+symbol, loop)
			declaration := resultAt(t, report, src, "func CountPositive")
			if !declaration.Supported() || declaration.Time.Expression != "1 + n" {
				t.Errorf("the declaration states %s, want the lifted bound", describeBound(declaration))
			}
		})
	}
}

// countPositiveValues is the reference shape's own body, written as ordinary Go and run
// for real, so a proved figure can be checked against an execution and not only against
// the analysis that produced it.
func countPositiveValues(values []int) int {
	count := 0
	for _, v := range values {
		if v > 0 {
			count++
		}
	}
	return count
}

// countPositiveFigures runs that same body with the two figures it already computes made
// visible. Nothing but those two counters differs from countPositiveValues, and the test
// below holds the counter, the counted increments and that body's own return to one
// another, so neither figure can drift away from the code it describes.
func countPositiveFigures(values []int) (evaluations, increments, counter int) {
	for _, v := range values {
		evaluations++
		if v > 0 {
			counter++
			increments++
		}
	}
	return evaluations, increments, counter
}

// TestConditionalFiguresMatchRealExecutions ties both proved figures to what the
// algorithm actually does over empty, all-positive, never-positive and mixed input.
//
// The block's figure is the exact count of its evaluations, and every input runs exactly
// one evaluation per element. The increment's figure is a span from zero to that same
// length, and each input lands inside it: never at all over empty input or an input with
// no positive element, every time over an all-positive input, and somewhere between over
// a mixed one. The counts below are handwritten from the fixtures, not read from the run.
func TestConditionalFiguresMatchRealExecutions(t *testing.T) {
	report, _ := analyzeSource(t, countPositive)
	block := resultAt(t, report, countPositive, "if v > 0 {")
	increment := resultAt(t, report, countPositive, "count++")
	if block.Cumulative == nil || increment.Cumulative == nil {
		t.Fatal("the shape carries no cumulative record")
	}
	if block.Cumulative.Kind != analysis.Theta || block.Cumulative.Count != "n" {
		t.Errorf("the block states %v with count %q, want an exact Θ with the length",
			block.Cumulative.Kind, block.Cumulative.Count)
	}
	if increment.Cumulative.Kind != analysis.BigO || increment.Cumulative.Count != "0 to n" {
		t.Errorf("the increment states %v with count %q, want a span from zero to the length",
			increment.Cumulative.Kind, increment.Cumulative.Count)
	}
	// The symbol both counts are written in is the length of the slice, which is what
	// ties a real run below to the figures the report states.
	if got := block.Cumulative.Dimension.Definition; got != "n = len(values)" {
		t.Errorf("the records measure %q, want the length of the slice", got)
	}
	cases := []struct {
		name        string
		values      []int
		evaluations int
		increments  int
	}{
		{"empty", []int{}, 0, 0},
		{"none positive", []int{-3, -1, 0}, 3, 0},
		{"all positive", []int{2, 4, 6}, 3, 3},
		{"mixed", []int{-2, 0, 5, 1, -7}, 5, 2},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			evaluations, increments, counter := countPositiveFigures(testCase.values)
			if evaluations != testCase.evaluations || evaluations != len(testCase.values) {
				t.Errorf("%d evaluations, want the %d the fixture states and the length it holds",
					evaluations, testCase.evaluations)
			}
			if increments != testCase.increments || counter != increments {
				t.Errorf("%d increments and a counter of %d, want the %d the fixture states",
					increments, counter, testCase.increments)
			}
			// The increment's proved count is the span from zero to the length, and a
			// real run has to land inside it.
			if increments < 0 || increments > len(testCase.values) {
				t.Errorf("%d increments fall outside the span 0 to %d", increments, len(testCase.values))
			}
			if got := countPositiveValues(testCase.values); got != counter {
				t.Errorf("the body returned %d, want the counter's %d", got, counter)
			}
		})
	}
}

// TestConditionalCounterIsLocalOnly covers the destinations the rule refuses: anything
// that is not one local integer counter the enclosing declaration declared before the
// loop.
//
// Every one of them leaves the range unproved, because the range's own count and time
// rest on the body completing and an if does not, so the refusal is total rather than a
// narrower claim.
func TestConditionalCounterIsLocalOnly(t *testing.T) {
	cases := map[string]string{
		"a package-level counter": `package demo

var count int

func CountPositive(values []int) int {
	for _, v := range values {
		if v > 0 {
			count++
		}
	}
	return count
}
`,
		"a parameter counter": `package demo

func CountPositive(values []int, count int) int {
	for _, v := range values {
		if v > 0 {
			count++
		}
	}
	return count
}
`,
		"a counter that is the range variable": `package demo

func CountPositive(values []int) int {
	for _, count := range values {
		if count > 0 {
			count++
		}
	}
	return count
}
`,
		"a counter that is the value, written as an add-assign": `package demo

func CountPositive(values []int) int {
	count := 0
	for _, v := range values {
		if v > 0 {
			v += 1
		}
	}
	return count
}
`,
		"a counter that is the value, written as an assign-add": `package demo

func CountPositive(values []int) int {
	count := 0
	for _, v := range values {
		if v > 0 {
			v = v + 1
		}
	}
	return count
}
`,
		"an index destination": `package demo

func CountPositive(values []int, counts []int) int {
	for _, v := range values {
		if v > 0 {
			counts[0]++
		}
	}
	return counts[0]
}
`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, src)
			checkUnproved(t, report)
		})
	}
}

// TestConditionalShapeRefusals covers the shapes that are not the reference one.
//
// Each fixture changes exactly one thing about the body, and each leaves the range and
// the declaration unproved with no cumulative record anywhere in the file. A declined
// declaration, a skip and a partial rule are untouched by all of them.
func TestConditionalShapeRefusals(t *testing.T) {
	cases := map[string]string{
		"an else clause": `package demo

func CountPositive(values []int) int {
	count := 0
	for _, v := range values {
		if v > 0 {
			count++
		} else {
			count--
		}
	}
	return count
}
`,
		"a second body statement": `package demo

func CountPositive(values []int) int {
	count := 0
	for _, v := range values {
		if v > 0 {
			count++
		}
		count += 1
	}
	return count
}
`,
		"the key compared instead of the value": `package demo

func CountPositive(values []int) int {
	count := 0
	for i, v := range values {
		if i > 0 {
			count++
		}
	}
	return count
}
`,
		"a header with no range value": `package demo

func CountPositive(values []int) int {
	count := 0
	for i := range values {
		if i > 0 {
			count++
		}
	}
	return count
}
`,
		"an unsigned element": `package demo

func CountPositive(values []uint) int {
	count := 0
	for _, v := range values {
		if v > 0 {
			count++
		}
	}
	return count
}
`,
		"a decrement": `package demo

func CountPositive(values []int) int {
	count := 0
	for _, v := range values {
		if v > 0 {
			count--
		}
	}
	return count
}
`,
		"an unrelated operand": `package demo

func CountPositive(values []int) int {
	count := 0
	other := 0
	for _, v := range values {
		if other > 0 {
			count++
		}
	}
	return count
}
`,
		"a division in the condition": `package demo

func CountPositive(values []int) int {
	count := 0
	for _, v := range values {
		if v/2 > 0 {
			count++
		}
	}
	return count
}
`,
		"a nested pair": `package demo

func CountPositive(values []int, others []int) int {
	count := 0
	for _, v := range values {
		for _, w := range others {
			if w > 0 {
				count++
			}
		}
	}
	return count
}
`,
		"a nonzero threshold": `package demo

func CountPositive(values []int) int {
	count := 0
	for _, v := range values {
		if v > 1 {
			count++
		}
	}
	return count
}
`,
		"a non-unit step": `package demo

func CountPositive(values []int) int {
	count := 0
	for _, v := range values {
		if v > 0 {
			count += 2
		}
	}
	return count
}
`,
		"a wrong RHS object in an assign-add": `package demo

func CountPositive(values []int) int {
	count := 0
	other := 0
	for _, v := range values {
		if v > 0 {
			count = other + 1
		}
	}
	return count
}
`,
		"a shadowed counter": `package demo

func CountPositive(values []int) int {
	count := 0
	for _, v := range values {
		if v > 0 {
			count := count + 1
			_ = count
		}
	}
	return count
}
`,
		"a call in the condition": `package demo

func CountPositive(values []int) int {
	count := 0
	for _, v := range values {
		if positive(v) {
			count++
		}
	}
	return count
}

func positive(v int) bool { return v > 0 }
`,
		"an early exit in the body": `package demo

func CountPositive(values []int) int {
	count := 0
	for _, v := range values {
		if v == 0 {
			continue
		}
	}
	return count
}
`,
		// The keyed header earns its proof only for the parameter read at its own key,
		// so each of these moves that one read away from it.
		"an offset index in a keyed guard": strings.Replace(countKeyed, "xs[i]", "xs[i+1]", 1),
		"a key the body modifies before the guard": `package demo

func CountPositive(xs []int) int {
	c := 0
	for i := range xs {
		i += 1
		if xs[i] > 0 {
			c += 1
		}
	}
	return c
}
`,
		"a key the body reassigns after the guard": `package demo

func CountPositive(xs []int) int {
	c := 0
	for i := range xs {
		if xs[i] > 0 {
			c += 1
		}
		i += 1
	}
	return c
}
`,
		"an unsigned element in a keyed guard": strings.Replace(countKeyed, "[]int", "[]uint", 1),
		"another slice at the keyed index": `package demo

func CountPositive(xs []int, ys []int) int {
	c := 0
	for i := range xs {
		if ys[i] > 0 {
			c += 1
		}
	}
	return c
}
`,
		"the keyed index itself as the destination": `package demo

func CountPositive(xs []int) int {
	c := 0
	for i := range xs {
		if xs[i] > 0 {
			i++
		}
	}
	return c
}
`,
		// The header must declare its own key, so a key the header assigns to storage
		// the declaration already holds is not fresh and guards nothing here.
		"a key the header assigns instead of declaring": `package demo

func CountPositive(xs []int) int {
	c := 0
	var i int
	for i = range xs {
		if xs[i] > 0 {
			c += 1
		}
	}
	return c
}
`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, src)
			checkUnproved(t, report)
		})
	}
}

// TestConditionalIncrementRefusesALift covers a proof that survives its surroundings.
//
// The range keeps its count, its bound and both records even though the declaration
// cannot be lifted, because the local proof does not depend on what the body holds
// outside the loop.
func TestConditionalIncrementRefusesALift(t *testing.T) {
	const src = `package demo

func CountPositive(values []int) int {
	count := 0
	for _, v := range values {
		if v > 0 {
			count++
		}
	}
	count += helper(count)
	return count
}

func helper(x int) int { return x }
`
	report, _ := analyzeSource(t, src)
	declaration := resultAt(t, report, src, "func CountPositive")
	if declaration.Supported() {
		t.Errorf("the declaration states %s, want it unsupported", describeBound(declaration))
	}
	loop := resultAt(t, report, src, "for _, v := range values {")
	if !loop.Supported() || loop.Time.Expression != "1 + n" {
		t.Errorf("the range states %s, want the proved bound", describeBound(loop))
	}
	block := resultAt(t, report, src, "if v > 0 {")
	if block.Cumulative == nil {
		t.Error("the block lost its record with the lift")
	}
	increment := resultAt(t, report, src, "count++")
	if increment.Cumulative == nil || increment.Cumulative.Kind != analysis.BigO {
		t.Errorf("the increment lost its upper bound with the lift: %+v", increment.Cumulative)
	}
}

// TestConditionalIncrementChoosesItsOwnSymbol covers the one collision the rule has to
// answer: a parameter that already owns the default symbol.
//
// The range's count, its bound, and both cumulative records are stated in the symbol the
// collision rule picked, so one letter never names two quantities in one annotation.
func TestConditionalIncrementChoosesItsOwnSymbol(t *testing.T) {
	const src = `package demo

func CountPositive(n []int) int {
	count := 0
	for _, v := range n {
		if v > 0 {
			count++
		}
	}
	return count
}
`
	report, _ := analyzeSource(t, src)
	loop := resultAt(t, report, src, "for _, v := range n {")
	if loop.Time.Dimension.Symbol != "m" || loop.Time.Dimension.Definition != "m = len(n)" {
		t.Fatalf("the range's size is %+v, want the non-default symbol", loop.Time.Dimension)
	}
	for _, anchor := range []string{"if v > 0 {", "count++"} {
		result := resultAt(t, report, src, anchor)
		if result.Cumulative == nil {
			t.Fatalf("%s carries no record", anchor)
		}
		if got := result.Cumulative.Dimension.Symbol; got != "m" {
			t.Errorf("%s states its work in %q, want the same symbol the range uses", anchor, got)
		}
		if got := result.Cumulative.Expression; got != "m" {
			t.Errorf("%s states its expression as %q, want only the symbol", anchor, got)
		}
	}
	if declaration := resultAt(t, report, src, "func CountPositive"); declaration.Time.Dimension.Symbol != "m" {
		t.Errorf("the declaration states its size as %+v", declaration.Time.Dimension)
	}
}

// sumValue and sumKeyed are the guarded sum: the body is the counting shape's own single
// if, except that the guarded statement adds the guarded element itself into the local
// instead of advancing it by one.
const (
	sumValue = `package demo

func SumPositive(xs []int) int {
	total := 0
	for _, v := range xs {
		if v > 0 {
			total += v
		}
	}
	return total
}
`
	sumKeyed = `package demo

func SumPositive(xs []int) int {
	total := 0
	for i := range xs {
		if xs[i] > 0 {
			total += xs[i]
		}
	}
	return total
}
`
)

// aboveThreshold guards either shape against a signed parameter and gives the
// declaration the parameter that guard needs, so the space shape's one-parameter
// signature no longer holds either.
func aboveThreshold(src string) string {
	src = strings.Replace(src, "> 0 {", "> limit {", 1)
	return strings.Replace(src, "xs []int) int", "xs []int, limit int) int", 1)
}

// TestConditionalGuardedAdditionIsProved covers the guarded sum in both headers and
// against both thresholds.
//
// The addition changes what the update does and nothing about what the rule proves: the
// range keeps Θ(1 + n) and its exact count, the block keeps its exact Θ(n) evaluations,
// and the update keeps the 0 to n span under O(n), because at most one addition can run
// per element whatever element it adds. Each row also asks the evidence to name the
// operation the body holds, so an addition is never reported as an increment.
func TestConditionalGuardedAdditionIsProved(t *testing.T) {
	cases := []struct {
		name          string
		src           string
		header, guard string
		update        string
		stateStorage  bool
	}{
		{"value header", sumValue, "for _, v := range xs {", "if v > 0 {", "total += v", true},
		{"keyed header", sumKeyed, "for i := range xs {", "if xs[i] > 0 {", "total += xs[i]", true},
		{"value header, parameter threshold", aboveThreshold(sumValue),
			"for _, v := range xs {", "if v > limit {", "total += v", false},
		{"keyed header, parameter threshold", aboveThreshold(sumKeyed),
			"for i := range xs {", "if xs[i] > limit {", "total += xs[i]", false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			if report.IllTyped {
				t.Fatalf("fixture is not well typed: %v", report.TypeErrors)
			}
			loop := resultAt(t, report, testCase.src, testCase.header)
			if !loop.Supported() || loop.Time.Expression != "1 + n" ||
				loop.Time.Certainty != analysis.CertaintyEstablished {
				t.Fatalf("the range states %s, want the proved linear bound", describeBound(loop))
			}
			if !strings.Contains(loop.Reason, "at most one addition") {
				t.Errorf("the range's reason %q never names the addition", loop.Reason)
			}
			block := resultAt(t, report, testCase.src, testCase.guard)
			if !block.Supported() || block.Time.Expression != "1" {
				t.Errorf("the block states %s, want its own Θ(1)", describeBound(block))
			}
			if block.Cumulative == nil {
				t.Fatal("the block carries no cumulative record")
			}
			checkConditionalRecord(t, block.Cumulative, analysis.CumulativeConditional, analysis.Theta, "n", "n", loop)
			if !strings.Contains(strings.Join(block.Time.Evidence, " "),
				"the only guarded operation adds that element into a local fixed-width integer") {
				t.Errorf("the block's evidence never names the addition: %v", block.Time.Evidence)
			}
			update := resultAt(t, report, testCase.src, testCase.update)
			if !update.Supported() || update.Time.Expression != "1" {
				t.Errorf("the update states %s, want its own Θ(1)", describeBound(update))
			}
			if update.Cumulative == nil {
				t.Fatal("the update carries no cumulative record")
			}
			checkConditionalRecord(t, update.Cumulative, analysis.CumulativeRange, analysis.BigO, "n", "0 to n", loop)
			if strings.Contains(strings.Join(update.Cumulative.Evidence, " "), "increment") {
				t.Errorf("the update's evidence reports an increment: %v", update.Cumulative.Evidence)
			}
			declaration := declarationOf(t, report, "SumPositive")
			if !declaration.Supported() || declaration.Time.Expression != "1 + n" {
				t.Errorf("the declaration states %s, want the lifted bound", describeBound(declaration))
			}
			if !testCase.stateStorage {
				if declaration.Space != nil {
					t.Errorf("a second parameter states storage: %+v", *declaration.Space)
				}
				return
			}
			if declaration.Space == nil || declaration.Space.Total == nil {
				t.Fatal("the declaration states no total space")
			}
			space := *declaration.Space
			wantMeasure(t, "additional space", space.Additional)
			wantMeasure(t, "output space", space.Output)
			if total := *space.Total; total.Kind != analysis.Theta || total.Expression != "1 + n" ||
				total.Certainty != analysis.CertaintyEstablished || len(total.Assumptions) != 0 ||
				total.Dimension != loop.Time.Dimension {
				t.Errorf("total space = %s(%s) at %v with %d assumptions over %+v, want an established "+
					"Θ(1 + n) in the bound's own size %+v", total.Kind, total.Expression, total.Certainty,
					len(total.Assumptions), total.Dimension, loop.Time.Dimension)
			}
		})
	}
}

// sumGuardedPositive is the reference shape's own body written as ordinary Go and run for
// real, with the additions it performs counted beside the sum it reaches.
func sumGuardedPositive(xs []int) (total, additions int) {
	for _, v := range xs {
		if v > 0 {
			additions++
			total += v
		}
	}
	return total, additions
}

// TestConditionalGuardedAdditionBoundsAnOverflowingSum holds the proved span to a real
// run, including the input that makes the sum wrap.
//
// The span is the whole of the data dependence and the value sits outside it: the two
// maxima row wraps the local to -2, and the additions stay at the length either way, so
// neither figure nor the linear bound moves with the value the local takes.
func TestConditionalGuardedAdditionBoundsAnOverflowingSum(t *testing.T) {
	cases := []struct {
		name      string
		values    []int
		additions int
		want      int
	}{
		{"nil", nil, 0, 0},
		{"empty", []int{}, 0, 0},
		{"one element", []int{7}, 1, 7},
		{"never positive", []int{-1, 0}, 0, 0},
		{"two maxima wrap", []int{math.MaxInt, math.MaxInt}, 2, -2},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			total, additions := sumGuardedPositive(testCase.values)
			if additions != testCase.additions || additions > len(testCase.values) || total != testCase.want {
				t.Errorf("the run gives %d additions and %d, want the %d and %d the fixture states",
					additions, total, testCase.additions, testCase.want)
			}
		})
	}
	report, _ := analyzeSource(t, sumValue)
	update := resultAt(t, report, sumValue, "total += v")
	if update.Cumulative == nil || update.Cumulative.Count != "0 to n" {
		t.Fatalf("the update states %+v, want the same 0 to n span", update.Cumulative)
	}
	if !strings.Contains(strings.Join(update.Cumulative.Evidence, " "), "overflow") {
		t.Errorf("the update's evidence never says the sum may overflow: %v", update.Cumulative.Evidence)
	}
}

// TestConditionalGuardedAdditionRefusals keeps the near misses of the addition honest.
//
// Every fixture is well-typed Go with nothing for the checker to report, so each refusal
// is the rule's alone, and each leaves the file with no growing bound and no cumulative
// record.
func TestConditionalGuardedAdditionRefusals(t *testing.T) {
	cases := map[string]string{
		"the key as the addend":         "package demo\n\nfunc SumPositive(xs []int) int { total := 0; for i := range xs { if xs[i] > 0 { total += i } }; return total }",
		"an offset index in the addend": strings.Replace(sumKeyed, "total += xs[i]", "total += xs[i+1]", 1),
		"another slice in the addend":   "package demo\n\nfunc SumPositive(xs []int, ys []int) int { total := 0; for i := range xs { if xs[i] > 0 { total += ys[i] } }; return total }",
		"a scaled addend":               strings.Replace(sumValue, "total += v", "total += v*2", 1),
		"a negated addend":              strings.Replace(sumValue, "total += v", "total += -v", 1),
		"the key as the destination":    "package demo\n\nfunc SumPositive(xs []int) int { total := 0; for i := range xs { if xs[i] > 0 { i += xs[i] } }; return total }",
		"an unsigned element":           "package demo\n\nfunc SumPositive(values []uint) uint { total := uint(0); for _, v := range values { if v > 0 { total += v } }; return total }",
		"another local as the addend":   "package demo\n\nfunc SumPositive(xs []int) int { total := 0; other := 0; for _, v := range xs { if v > 0 { total += other } }; return total }",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("refusal fixture is not well typed: %v", report.TypeErrors)
			}
			checkUnproved(t, report)
		})
	}
}

// checkConditionalRecord asserts one cumulative record of the conditional shape.
func checkConditionalRecord(t *testing.T, record *analysis.Cumulative,
	over analysis.CumulativeLoop, kind analysis.Kind, symbol, count string, loop analysis.Result) {
	t.Helper()
	if record.Over != over {
		t.Errorf("over = %v, want %v", record.Over, over)
	}
	if record.Kind != kind {
		t.Errorf("kind = %v, want %v", record.Kind, kind)
	}
	if record.Expression != symbol {
		t.Errorf("expression = %q, want only the symbol %q", record.Expression, symbol)
	}
	if record.Count != count {
		t.Errorf("count = %q, want %q", record.Count, count)
	}
	if record.Certainty != analysis.CertaintyEstablished {
		t.Errorf("certainty = %v, want established", record.Certainty)
	}
	if record.Scope != "one entry into the enclosing range loop" {
		t.Errorf("scope = %q", record.Scope)
	}
	if want := loop.Target.Range.Start.Line; record.Loop != want {
		t.Errorf("the record names the loop at line %d, want the enclosing one at line %d", record.Loop, want)
	}
	if record.Dimension != loop.Time.Dimension {
		t.Errorf("dimension %+v differs from the range's %+v", record.Dimension, loop.Time.Dimension)
	}
	if len(record.Evidence) == 0 {
		t.Error("the record carries no evidence")
	}
	for _, clause := range record.Evidence {
		if strings.TrimSpace(clause) == "" {
			t.Error("the record carries a blank evidence clause")
		}
	}
}

// checkUnproved asserts a refusal is total: nothing in the file states a bound that
// grows, and no result carries a cumulative record.
func checkUnproved(t *testing.T, report analysis.Report) {
	t.Helper()
	for _, result := range report.Results {
		if result.Supported() && result.Time.Growth != analysis.GrowthConstant {
			t.Errorf("%s line %d states %s, want only constants", result.Kind,
				result.Target.Range.Start.Line, describeBound(result))
		}
		if result.Cumulative != nil {
			t.Errorf("%s line %d carries a record: %+v", result.Kind,
				result.Target.Range.Start.Line, *result.Cumulative)
		}
	}
}
