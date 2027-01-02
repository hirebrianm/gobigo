package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/checkreport"
)

// These tests are the working consumer of the internal growth trial. Every report
// below is the real JSON output of a check over a real source file by the same
// build that reads it, decoded through checkreport.Decode before the trial sees
// it, and every side is paired with the declaration parsed back out of the very
// file that check read. Nothing here hand-builds a bound or restates a parameter.
//
// The trial scores one declaration pair under a premise the reviewer states. The
// premises about the two sources as work are the reviewer's and no report can
// carry them, so each test states them and then removes one, which is what keeps
// the scored directions from resting on a signature, a file name or a growth
// class. One pair below changes the task under an unchanged signature, so no
// fixture here leaves a premise the sources contradict unstated.

// growthHelperSource is the healthy neighbour both sides of the pair carry: a
// constant declaration beside the work under comparison.
const growthHelperSource = `
// Helper adds two lengths and stays constant.
func Helper(xs, ys []int) int { return len(xs) + len(ys) }
`

// growthProductSource is the settled comparison's first side: the same two []int
// arguments with every cross product summed.
const growthProductSource = `package demo

// Cross sums every product of the two slices.
func Cross(xs, ys []int) int {
	total := 0
	for _, x := range xs {
		for _, y := range ys {
			total += x * y
		}
	}
	return total
}
` + growthHelperSource

// growthSumSource restructures the same work: each slice is traversed once and the
// two sums are multiplied. The bound is a sum of the same two lengths instead of a
// product of them.
const growthSumSource = `package demo

// Cross sums each slice once and multiplies the two sums.
func Cross(xs, ys []int) int {
	a := 0
	for _, x := range xs {
		a += x
	}
	b := 0
	for _, y := range ys {
		b += y
	}
	return a * b
}
` + growthHelperSource

// growthRenamedSource is growthSumSource with the declaration and both parameters
// renamed, so the pair has to be matched by position.
const growthRenamedSource = `package demo

// Totals multiplies the two sums after one traversal of each slice.
func Totals(left, right []int) int {
	sum := 0
	for _, value := range left {
		sum += value
	}
	product := 0
	for _, value := range right {
		product += value
	}
	return sum * product
}
` + growthHelperSource

// growthConstantSource and growthOneFormalSource are one body of constant work
// stated over one signature and over the same signature with a second parameter
// added, so the two established bounds differ in arity alone.
const growthConstantSource = `package demo

// Cross states a constant over the two slices it takes.
func Cross(xs, ys []int) int { return 0 }
`

const growthOneFormalSource = `package demo

// Cross states a constant over the one slice it takes.
func Cross(xs []int) int { return 0 }
`

// growthRangeSource and growthMixedSource are the same work proved two ways: the
// pair of range traversals states an established bound, and the mixed indexed and
// range form states the same bound on the built-in length — conditionally in file
// mode, where nothing rules out an unchecked sibling shadowing it, and established
// under --package once the intact active set settles that premise.
const growthRangeSource = `package demo

// Range sums every pair with two range traversals.
func Range(xs, ys []int) int {
	total := 0
	for _, x := range xs {
		for _, y := range ys {
			total += x + y
		}
	}
	return total
}
`

const growthMixedSource = `package demo

// Mixed sums every pair with an indexed outer traversal.
func Mixed(xs, ys []int) int {
	total := 0
	for i := 0; i < len(xs); i++ {
		for _, y := range ys {
			total += xs[i] + y
		}
	}
	return total
}
`

// growthRun is one live check: the report it produced and the workspace it ran in.
type growthRun struct {
	report checkreport.Report
	root   string
	file   string
}

// check runs one constant-budget check over one file of a fresh workspace and
// returns the report it decoded, requiring the exit status the fixture states.
func check(t *testing.T, file, source string, packageMode bool, want int) growthRun {
	t.Helper()
	root := workspace(t, map[string]string{file: source})
	args := []string{"check", "--json", "--max-time=" + budgetToken}
	if packageMode {
		args = append(args, "--package")
	}
	args = append(args, file)
	stdout, stderr, code := execute(t, args...)
	if code != want {
		t.Fatalf("check %s in package mode %v: code=%d, want %d (stderr %q)\n%s", file, packageMode,
			code, want, stderr, stdout)
	}
	decoded, err := checkreport.Decode([]byte(stdout))
	if err != nil {
		t.Fatalf("Decode the report: %v\n%s", err, stdout)
	}
	return growthRun{report: decoded, root: root, file: file}
}

// side pairs the declaration a report names with the declaration the very source
// file that check read declares under that name. The pairing is the reviewer's,
// and this is what makes it the same source rather than a copy of it.
func (r growthRun) side(t *testing.T, name string) checkreport.GrowthSide {
	t.Helper()
	parsed, err := parser.ParseFile(token.NewFileSet(), filepath.Join(r.root, r.file), nil,
		parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse the source the check read: %v", err)
	}
	for _, decl := range parsed.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if ok && fn.Name.Name == strings.TrimPrefix(name, "func ") {
			return checkreport.GrowthSide{File: r.file, Name: name, Source: parsed, Decl: fn}
		}
	}
	t.Fatalf("the source the check read declares no %q", name)
	return checkreport.GrowthSide{}
}

// finding returns the one finding of one name, so an assertion reads the bound the
// report actually carries.
func (r growthRun) finding(t *testing.T, name string) checkreport.Finding {
	t.Helper()
	for _, found := range r.report.Findings {
		if found.Name == name {
			return found
		}
	}
	t.Fatalf("the report carries no finding named %q: %+v", name, r.report.Findings)
	return checkreport.Finding{}
}

// growthReviewed states the reviewer's premise for one pair of live declarations.
// Equal lengths is the caller's, because it is the one premise that decides which
// classes the stated domain orders.
func growthReviewed(matched bool, before, after checkreport.GrowthSide, positions ...int) checkreport.GrowthReview {
	return checkreport.GrowthReview{
		SameTask: true, Completes: true, SameModel: true, FittingArithmetic: true,
		DomainStated: true, EqualLengths: matched,
		Match: checkreport.GrowthMatch{Before: before, After: after, Positions: positions},
	}
}

// compare scores one pair of live runs.
func compare(t *testing.T, matched bool, before growthRun, after growthRun, name string,
	positions ...int,
) checkreport.GrowthComparison {
	t.Helper()
	comparison, err := checkreport.CompareGrowth(before.report, after.report,
		growthReviewed(matched, before.side(t, name), after.side(t, name), positions...))
	if err != nil {
		t.Fatalf("CompareGrowth: %v", err)
	}
	return comparison
}

// TestCompareGrowthScoresTheSettledPairReduction is the settled claim: over the
// domain the reviewer states, where every charged position denotes one common
// nonnegative length, the product form is above the sum form. The direction
// follows the order of the pair, a report compared with itself is equivalent, and
// the domain the reviewer did not state leaves the same two bounds unordered.
func TestCompareGrowthScoresTheSettledPairReduction(t *testing.T) {
	product := check(t, "cross.go", growthProductSource, true, checkNeedsImprovement)
	sum := check(t, "cross.go", growthSumSource, true, checkNeedsImprovement)

	// The two reports really do carry the two bounds the trial reads, both
	// established over the same two slice lengths, and both proved over budget.
	for _, side := range []struct {
		run    growthRun
		growth string
	}{
		{product, "nested"},
		{sum, "sequential"},
	} {
		finding := side.run.finding(t, "func Cross")
		if finding.Verdict != "over" || finding.Time.Kind != "theta" ||
			finding.Time.Growth != side.growth || finding.Time.Certainty != "established" {
			t.Errorf("Cross = %+v, want an established %s bound proved over", finding, side.growth)
		}
		if len(finding.Time.Dimensions) != 2 {
			t.Errorf("Cross states %d size(s), want the two slice lengths", len(finding.Time.Dimensions))
		}
	}

	reduce := compare(t, true, product, sum, "func Cross", 0, 1)
	if reduce.Direction != checkreport.GrowthReduced || reduce.Reason != "" {
		t.Errorf("product against sum = %+v, want a reduction", reduce)
	}

	increase := compare(t, true, sum, product, "func Cross", 0, 1)
	if increase.Direction != checkreport.GrowthIncreased || increase.Reason != "" {
		t.Errorf("sum against product = %+v, want an increase", increase)
	}

	self := compare(t, true, product, product, "func Cross", 0, 1)
	if self.Direction != checkreport.GrowthEquivalent || self.Reason != "" {
		t.Errorf("product against itself = %+v, want equivalent", self)
	}

	// Without the stated domain the same two bounds are not ordered, which is the
	// abstention the unrestricted comparison keeps.
	abstain := compare(t, false, product, sum, "func Cross", 0, 1)
	if abstain.Direction != "" ||
		abstain.Reason != "the nested and sequential bounds are not ordered over the stated domain" {
		t.Errorf("unordered domain = %+v, want the abstention with its reason", abstain)
	}
}

// TestCompareGrowthMatchesARenameOverLiveReports covers the match surviving a
// rename on the newer side: the declaration and both parameters change their names
// and the work stays the same, so the charge binds by position.
func TestCompareGrowthMatchesARenameOverLiveReports(t *testing.T) {
	product := check(t, "cross.go", growthProductSource, true, checkNeedsImprovement)
	renamed := check(t, "cross.go", growthRenamedSource, true, checkNeedsImprovement)

	review := growthReviewed(true,
		product.side(t, "func Cross"), renamed.side(t, "func Totals"), 0, 1)
	comparison, err := checkreport.CompareGrowth(product.report, renamed.report, review)
	if err != nil {
		t.Fatalf("CompareGrowth: %v", err)
	}
	if comparison.Direction != checkreport.GrowthReduced || comparison.Reason != "" {
		t.Errorf("renamed pair = %+v, want the same reduction the unnamed pair states", comparison)
	}

	// The healthy neighbour keeps its own result on both sides, and naming it does
	// not disturb the pair above.
	for _, run := range []growthRun{product, renamed} {
		helper := run.finding(t, "func Helper")
		if helper.Verdict != "within" || helper.Time.Growth != "constant" {
			t.Errorf("Helper = %+v, want the constant it always proved", helper)
		}
	}
}

// TestCompareGrowthRefusesWithoutTheStatedTask keeps the control no report can
// answer. The two declarations do the same work, which is why a direction follows
// while the premise stands, and the trial stops the moment the reviewer withdraws
// it: nothing in the two reports, their signatures or their bounds states it.
func TestCompareGrowthRefusesWithoutTheStatedTask(t *testing.T) {
	product := check(t, "cross.go", growthProductSource, true, checkNeedsImprovement)
	sum := check(t, "cross.go", growthSumSource, true, checkNeedsImprovement)

	granted := compare(t, true, product, sum, "func Cross", 0, 1)
	if granted.Direction != checkreport.GrowthReduced || granted.Reason != "" {
		t.Errorf("the same work = %+v, want the reduction it states", granted)
	}

	review := growthReviewed(true, product.side(t, "func Cross"), sum.side(t, "func Cross"), 0, 1)
	review.SameTask = false
	withdrawn, err := checkreport.CompareGrowth(product.report, sum.report, review)
	if err != nil {
		t.Fatalf("CompareGrowth: %v", err)
	}
	if withdrawn.Direction != "" ||
		withdrawn.Reason != "the reviewer has not established that the two declarations do the same task" {
		t.Errorf("withdrawn premise = %+v, want no direction and the premise named", withdrawn)
	}

	// A review that states nothing at all licenses nothing either, which is what
	// keeps two matching reports from approving themselves.
	none, err := checkreport.CompareGrowth(product.report, sum.report, checkreport.GrowthReview{
		Match: checkreport.GrowthMatch{
			Before: product.side(t, "func Cross"), After: sum.side(t, "func Cross"), Positions: []int{0, 1},
		},
	})
	if err != nil {
		t.Fatalf("CompareGrowth: %v", err)
	}
	if none.Direction != "" || none.Reason == "" {
		t.Errorf("an unstated review scored %+v, want a reasoned refusal", none)
	}

	// The same control over work that actually changed: one operation of the product
	// body sums the pair instead, so the signature, the two reports and the proved
	// bound all stay while the task does not. Nothing in the documents states the
	// change, so only the withdrawn premise can stop it here.
	changed := strings.ReplaceAll(growthProductSource, "total += x * y", "total += x + y")
	if changed == growthProductSource {
		t.Fatal("the fixture source holds no inner accumulation to replace")
	}
	other := check(t, "cross.go", changed, true, checkNeedsImprovement)
	if found := other.finding(t, "func Cross"); found.Time.Growth != "nested" ||
		found.Time.Certainty != "established" {
		t.Errorf("Cross = %+v, want the same established nested bound the product states", found)
	}
	changedTask := growthReviewed(true, product.side(t, "func Cross"), other.side(t, "func Cross"), 0, 1)
	changedTask.SameTask = false
	otherWork, err := checkreport.CompareGrowth(product.report, other.report, changedTask)
	if err != nil {
		t.Fatalf("CompareGrowth: %v", err)
	}
	if otherWork.Direction != "" ||
		otherWork.Reason != "the reviewer has not established that the two declarations do the same task" {
		t.Errorf("changed work = %+v, want no direction and the premise named", otherWork)
	}
}

// TestCompareGrowthRefusesChangedInput keeps the binding honest over live reports:
// one body of work stated over two signatures, the newer declaring one parameter
// fewer. The charged position binds to one []int on each side and both bounds are
// established, so the arity is the only difference, and the trial stops rather than
// scoring two signatures that are not one.
func TestCompareGrowthRefusesChangedInput(t *testing.T) {
	wide := check(t, "cross.go", growthConstantSource, true, exitSuccess)
	narrow := check(t, "cross.go", growthOneFormalSource, true, exitSuccess)

	// Both sides really do carry one established constant bound, which is what
	// makes the arity the only difference between them.
	for _, run := range []growthRun{wide, narrow} {
		finding := run.finding(t, "func Cross")
		if finding.Time.Growth != "constant" || finding.Time.Certainty != "established" ||
			len(finding.Time.Dimensions) != 0 {
			t.Errorf("Cross = %+v, want the established constant bound", finding)
		}
	}

	comparison, err := checkreport.CompareGrowth(wide.report, narrow.report,
		growthReviewed(true, wide.side(t, "func Cross"), narrow.side(t, "func Cross"), 0))
	if err != nil {
		t.Fatalf("CompareGrowth: %v", err)
	}
	if comparison.Direction != "" {
		t.Errorf("direction = %q, want none (reason %q)", comparison.Direction, comparison.Reason)
	}
	const want = "the before and after declarations state 2 and 1 parameter(s), so they are not one signature"
	if comparison.Reason != want {
		t.Errorf("reason = %q, want %q", comparison.Reason, want)
	}
}

// TestCompareGrowthRefusesAConditionalBound keeps the certainty control over one
// piece of work proved two ways. In file mode the range pair states an established
// bound and the mixed form states the same bound conditionally, because no checked
// set settles the built-in length the mixed form's guard rests on, so the trial
// refuses instead of ranking a proof it does not have, whichever side the
// assumption is on. Under --package the intact active set settles that premise and
// the mixed form states the same established bound, so the two become equivalent
// in both directions.
func TestCompareGrowthRefusesAConditionalBound(t *testing.T) {
	established := check(t, "range.go", growthRangeSource, false, checkNeedsImprovement)
	conditional := check(t, "mixed.go", growthMixedSource, false, checkInconclusive)

	if settled := established.finding(t, "func Range"); settled.Time.Growth != "nested" ||
		settled.Time.Certainty != "established" {
		t.Errorf("Range = %+v, want the established nested bound", settled)
	}
	if mixed := conditional.finding(t, "func Mixed"); mixed.Time.Growth != "nested" ||
		mixed.Time.Certainty != "conditional" {
		t.Fatalf("Mixed = %+v, want the conditional nested bound", mixed)
	}

	// Under --package the intact single-file active set settles the length premise
	// the mixed form's guard rests on, so both sides state the same established
	// nested bound and the comparison scores equivalence in both directions.
	packagedRange := check(t, "range.go", growthRangeSource, true, checkNeedsImprovement)
	packagedMixed := check(t, "mixed.go", growthMixedSource, true, checkNeedsImprovement)
	if mixed := packagedMixed.finding(t, "func Mixed"); mixed.Time.Growth != "nested" ||
		mixed.Time.Certainty != "established" {
		t.Fatalf("Mixed = %+v, want the established nested bound", mixed)
	}

	for _, pair := range []struct {
		name                  string
		before, after         growthRun
		beforeName, afterName string
		want                  string
		reasons               []string
	}{
		{name: "a conditional newer bound", before: established, after: conditional,
			beforeName: "func Range", afterName: "func Mixed",
			reasons: []string{"the after bound for ", "rests on assumptions"}},
		{name: "a conditional older bound", before: conditional, after: established,
			beforeName: "func Mixed", afterName: "func Range",
			reasons: []string{"the before bound for ", "rests on assumptions"}},
		{name: "the established newer bound", before: packagedRange, after: packagedMixed,
			beforeName: "func Range", afterName: "func Mixed",
			want: checkreport.GrowthEquivalent},
		{name: "the established older bound", before: packagedMixed, after: packagedRange,
			beforeName: "func Mixed", afterName: "func Range",
			want: checkreport.GrowthEquivalent},
	} {
		t.Run(pair.name, func(t *testing.T) {
			review := growthReviewed(true, pair.before.side(t, pair.beforeName),
				pair.after.side(t, pair.afterName), 0, 1)
			comparison, err := checkreport.CompareGrowth(pair.before.report, pair.after.report, review)
			if err != nil {
				t.Fatalf("CompareGrowth: %v", err)
			}
			if comparison.Direction != pair.want {
				t.Errorf("direction = %q, want %q (reason %q)", comparison.Direction, pair.want, comparison.Reason)
			}
			for _, want := range pair.reasons {
				if !strings.Contains(comparison.Reason, want) {
					t.Errorf("reason = %q, want it to name %q", comparison.Reason, want)
				}
			}
			if pair.want == checkreport.GrowthEquivalent && comparison.Reason != "" {
				t.Errorf("the equivalent pair carries a reason: %q", comparison.Reason)
			}
		})
	}
}

// TestCompareGrowthRefusesAnAbsentDeclaration covers the key the shared index
// already refuses: a name one report does not carry states no bound to compare.
func TestCompareGrowthRefusesAnAbsentDeclaration(t *testing.T) {
	product := check(t, "cross.go", growthProductSource, true, checkNeedsImprovement)

	review := growthReviewed(true, product.side(t, "func Cross"),
		checkreport.GrowthSide{File: "cross.go", Name: "func Missing"}, 0, 1)
	comparison, err := checkreport.CompareGrowth(product.report, product.report, review)
	if err != nil {
		t.Fatalf("CompareGrowth: %v", err)
	}
	if comparison.Direction != "" {
		t.Errorf("direction = %q, want none (reason %q)", comparison.Direction, comparison.Reason)
	}
	const want = "the after report carries no entry for cross.go: func Missing"
	if comparison.Reason != want {
		t.Errorf("reason = %q, want %q", comparison.Reason, want)
	}
}

// TestCompareGrowthRefusesDifferentModes keeps the observable the cost-model
// premise cannot override: the same declaration measured over one file and over a
// package is not one model, whatever the reviewer states.
func TestCompareGrowthRefusesDifferentModes(t *testing.T) {
	packaged := check(t, "cross.go", growthProductSource, true, checkNeedsImprovement)
	isolated := check(t, "cross.go", growthProductSource, false, checkNeedsImprovement)

	comparison, err := checkreport.CompareGrowth(isolated.report, packaged.report,
		growthReviewed(true, isolated.side(t, "func Cross"), packaged.side(t, "func Cross"), 0, 1))
	if err != nil {
		t.Fatalf("CompareGrowth: %v", err)
	}
	if comparison.Direction != "" {
		t.Errorf("direction = %q, want none (reason %q)", comparison.Direction, comparison.Reason)
	}
	const want = `the two reports run in "file" and "package", which are not one model`
	if comparison.Reason != want {
		t.Errorf("reason = %q, want %q", comparison.Reason, want)
	}
}

// TestCompareGrowthRefusesAnInvalidReport keeps the one distinction this makes at
// the error level: a document that is not a valid report is an error and states no
// result, and a document that is one but scores nothing is a reasoned result.
func TestCompareGrowthRefusesAnInvalidReport(t *testing.T) {
	product := check(t, "cross.go", growthProductSource, true, checkNeedsImprovement)
	broken := product.report
	broken.Counts.Evaluated++

	// A finding states a Θ relation only, so the relation of a cumulative
	// annotation is a document read no further than its decoder, however sound the
	// rest of the report is. The findings are cloned first, so the report every
	// sound document here shares keeps its own slice and the two controls cannot
	// mask each other.
	annotation := product.report
	annotation.Findings = slices.Clone(product.report.Findings)
	annotation.Findings[0].Time.Kind = "o"

	cases := []struct {
		name          string
		before, after checkreport.Report
		wantError     string
	}{
		{name: "a broken older report", before: broken, after: product.report, wantError: "counts.evaluated"},
		{name: "a broken newer report", before: product.report, after: broken, wantError: "counts.evaluated"},
		{name: "an annotated older report", before: annotation, after: product.report, wantError: "kind:"},
		{name: "an annotated newer report", before: product.report, after: annotation, wantError: "kind:"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			comparison, err := checkreport.CompareGrowth(testCase.before, testCase.after,
				growthReviewed(true, product.side(t, "func Cross"), product.side(t, "func Cross"), 0, 1))
			if err == nil {
				t.Fatalf("CompareGrowth accepted a document that is not a valid report: %+v", comparison)
			}
			if comparison.Direction != "" || comparison.Reason != "" {
				t.Errorf("an invalid report also stated a result: %+v", comparison)
			}
			if !strings.Contains(err.Error(), testCase.wantError) {
				t.Errorf("error = %q, want it to name %q", err, testCase.wantError)
			}
		})
	}

	// The untouched report still scores, which is what the clone above keeps true.
	if comparison, err := checkreport.CompareGrowth(product.report, product.report,
		growthReviewed(true, product.side(t, "func Cross"), product.side(t, "func Cross"), 0, 1)); err != nil ||
		comparison.Direction != checkreport.GrowthEquivalent {
		t.Errorf("the untouched report = %+v, %v, want an equivalent direction", comparison, err)
	}
}
