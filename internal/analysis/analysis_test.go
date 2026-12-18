package analysis_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"sync"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// TestZeroValuesAssertNothing covers the requirement that no unsupported zero
// value implies success.
//
// The zero Bound and the zero Result must read as "no result", so a caller that
// forgot to fill one in cannot mistake it for a classification. Kind's zero value
// is Unknown, Expression is empty, and Certainty's zero value is
// CertaintyUnknown, which is what makes Supported report false.
func TestZeroValuesAssertNothing(t *testing.T) {
	var bound analysis.Bound
	if bound.Kind != analysis.Unknown {
		t.Errorf("the zero Kind is %v, want Unknown", bound.Kind)
	}
	if bound.Expression != "" {
		t.Errorf("the zero Bound carries expression %q", bound.Expression)
	}
	if bound.Certainty != analysis.CertaintyUnknown {
		t.Errorf("the zero Certainty is %v, want CertaintyUnknown", bound.Certainty)
	}
	if bound.Supported() {
		t.Error("the zero Bound reports itself supported")
	}

	var result analysis.Result
	if result.Target != nil {
		t.Error("the zero Result carries a target")
	}
	if result.Supported() {
		t.Error("the zero Result reports itself supported")
	}
	if result.Kind != analysis.TargetUnknown {
		t.Errorf("the zero TargetKind is %v, want TargetUnknown", result.Kind)
	}
}

// TestKindNames covers the constant names and their rendering.
func TestKindNames(t *testing.T) {
	if analysis.Unknown.String() != "unknown" {
		t.Errorf("Unknown renders as %q", analysis.Unknown.String())
	}
	if analysis.Theta.String() != "Θ" {
		t.Errorf("Theta renders as %q", analysis.Theta.String())
	}
	if analysis.CertaintyUnknown.String() != "unknown" {
		t.Errorf("CertaintyUnknown renders as %q", analysis.CertaintyUnknown.String())
	}
	if analysis.CertaintyEstablished.String() != "established" {
		t.Errorf("CertaintyEstablished renders as %q", analysis.CertaintyEstablished.String())
	}
	if analysis.CertaintyConditional.String() != "conditional" {
		t.Errorf("CertaintyConditional renders as %q", analysis.CertaintyConditional.String())
	}
}

// TestIncompleteParseFailsWithNoResults covers the requirement that an incomplete
// parse fails and produces nothing.
//
// Discovery recovers what it can from malformed source and marks the result
// incomplete. Those recovered nodes are parser artifacts: their shapes and
// positions are not proof of anything, so classifying them would be worse than
// refusing. The error must come back with no results at all.
func TestIncompleteParseFailsWithNoResults(t *testing.T) {
	const src = "package demo\n\nfunc Broken( {\n"
	file := syntax.Discover([]source.Snapshot{{Path: fixturePath, Data: []byte(src)}})[0]
	if file.Complete {
		t.Fatal("the fixture parsed completely; it is meant to be malformed")
	}
	report, err := analysis.Analyze(file)
	if err == nil {
		t.Fatal("Analyze accepted an incomplete file")
	}
	if len(report.Results) != 0 {
		t.Errorf("the failed analysis carries %d results", len(report.Results))
	}
}

// TestMissingFileRootFails covers a discovery result that holds no file node.
//
// Analysis works from the file's own syntax tree, so a result with no nodes, or
// whose first node is not the file, has nothing to work from. It must fail rather
// than analyze an empty or unrelated tree.
func TestMissingFileRootFails(t *testing.T) {
	cases := map[string]syntax.File{
		"no nodes": {},
		"wrong root": {
			Path:  fixturePath,
			Nodes: []*syntax.Node{{Node: &ast.Ident{}, Range: syntax.Range{}}},
		},
		"nil first node": {
			Path:  fixturePath,
			Nodes: []*syntax.Node{nil},
		},
	}
	for name, file := range cases {
		t.Run(name, func(t *testing.T) {
			report, err := analysis.Analyze(file)
			if err == nil {
				t.Fatal("Analyze accepted a file with no usable root")
			}
			if len(report.Results) != 0 {
				t.Errorf("the failed analysis carries %d results", len(report.Results))
			}
		})
	}
}

// TestZeroFileFails covers the zero discovery result.
func TestZeroFileFails(t *testing.T) {
	if _, err := analysis.Analyze(syntax.File{}); err == nil {
		t.Fatal("Analyze accepted the zero syntax.File")
	}
}

// TestUndiscoverableFileFails covers a File this package did not discover.
//
// Such a File carries no token file, so no checker can resolve its positions.
// That must be reported rather than worked around with synthesized positions.
func TestUndiscoverableFileFails(t *testing.T) {
	parsed, err := parseFixture(t, "package demo\n\nfunc F() int { return 1 }\n")
	if err != nil {
		t.Fatalf("parsing the fixture: %v", err)
	}
	file := syntax.File{Path: fixturePath, Complete: true, Nodes: []*syntax.Node{{Node: parsed}}}
	if _, analyzeErr := analysis.Analyze(file); analyzeErr == nil {
		t.Fatal("Analyze accepted a discovery result carrying no token file")
	}
}

// TestResultsAreInDiscoveryOrder covers determinism of ordering.
//
// Results come back in the order discovery reported the nodes, which is the
// depth-first pre-order of the syntax tree. The order must not depend on map
// iteration, on goroutine scheduling, or on how the traversal happens to reach a
// node.
func TestResultsAreInDiscoveryOrder(t *testing.T) {
	const src = `package demo

type T struct{ n int }

func (t T) Value() int { return t.n }

func Sum(xs []int) int {
	total := 0
	for _, x := range xs {
		total += x
	}
	return total
}
`
	report, file := analyzeSource(t, src)
	requireResultsInDiscoveryOrder(t, report, file)
}

// requireResultsInDiscoveryOrder asserts that report.Results names the very nodes
// discovery reported, and that it does so in the order discovery walked the tree.
func requireResultsInDiscoveryOrder(t *testing.T, report analysis.Report, file syntax.File) {
	t.Helper()
	index := map[*syntax.Node]int{}
	for i, node := range file.Nodes {
		if _, seen := index[node]; !seen {
			index[node] = i
		}
	}
	previous := -1
	for i, result := range report.Results {
		if result.Target == nil {
			t.Fatalf("result %d has no target", i)
		}
		position, ok := index[result.Target]
		if !ok {
			t.Fatalf("result %d names a node the discovery result does not hold", i)
		}
		if position <= previous {
			t.Errorf("result %d is out of discovery order: %d follows %d", i, position, previous)
		}
		previous = position
	}
}

// TestTargetIsTheExactDiscoveredNode covers the requirement that a result names
// the very node discovery reported.
//
// Identity, not equality of fields: a reparse would produce nodes that look the
// same and are not the ones the caller holds, and a caller could not map a result
// back to its source location. Every target must be found by pointer comparison
// in the discovery result.
func TestTargetIsTheExactDiscoveredNode(t *testing.T) {
	const src = `package demo

func F(xs []int) int {
	n := len(xs)
	return n
}
`
	report, file := analyzeSource(t, src)
	if len(report.Results) == 0 {
		t.Fatal("the analysis produced no results")
	}
	requireResultsInDiscoveryOrder(t, report, file)
}

// TestEveryResultCarriesAReason covers the requirement that no result can be read
// without its justification.
func TestEveryResultCarriesAReason(t *testing.T) {
	const src = `package demo

func F(xs []int) int {
	if len(xs) > 0 {
		return xs[0]
	}
	return 0
}
`
	report, _ := analyzeSource(t, src)
	if len(report.Results) == 0 {
		t.Fatal("the analysis produced no results")
	}
	for i, result := range report.Results {
		if result.Reason == "" {
			t.Errorf("result %d (%v %s) has no reason", i, result.Kind, result.Name)
		}
		if result.Target == nil {
			t.Errorf("result %d has no target", i)
		}
	}
}

// TestNoTargetIsReportedTwice covers the absence of duplicated work.
//
// One traversal records each target once, and a statement that is also composed
// into its enclosing declaration's bound must not be reported twice.
func TestNoTargetIsReportedTwice(t *testing.T) {
	const src = `package demo

func F(xs []int) int {
	total := 0
	for _, x := range xs {
		total += x
	}
	if total > 0 {
		total++
	}
	return total
}
`
	report, _ := analyzeSource(t, src)
	seen := map[*syntax.Node]int{}
	for i, result := range report.Results {
		if first, exists := seen[result.Target]; exists {
			t.Errorf("results %d and %d name the same node", first, i)
		}
		seen[result.Target] = i
	}
}

// TestStructuralBlocksAreNotReported covers the requirement that structural blocks
// need no record of their own.
//
// A bare block performs nothing, so it gets no result; the statements it holds are
// reported on their own.
func TestStructuralBlocksAreNotReported(t *testing.T) {
	const src = `package demo

func F() int {
	{
		return 1
	}
}
`
	report, file := analyzeSource(t, src)
	for _, result := range report.Results {
		if _, isBlock := result.Target.Node.(*ast.BlockStmt); isBlock {
			t.Errorf("a bare block was reported as a result: %s", result.Reason)
		}
	}
	// The block is still discovered, so its absence from the results is the
	// analyzer's choice rather than discovery never seeing it.
	found := false
	for _, node := range file.Nodes {
		if _, isBlock := node.Node.(*ast.BlockStmt); isBlock {
			found = true
		}
	}
	if !found {
		t.Error("the fixture has no block statement; it does not test what it means to")
	}
}

// TestRepeatedAnalysisIsIdentical covers determinism across calls.
//
// The same file analyzed twice must produce the same report, including the same
// ordering, the same evidence, and the same assumptions. Nothing may be retained
// between calls in a way that changes the second result.
func TestRepeatedAnalysisIsIdentical(t *testing.T) {
	const src = `package demo

func F(xs []int) int {
	n := len(xs)
	total := n * 2
	for i := 0; i < n; i++ {
		total += i
	}
	return total
}
`
	file := discoverSource(t, src)
	first, err := analysis.Analyze(file)
	if err != nil {
		t.Fatalf("first analysis: %v", err)
	}
	for attempt := 2; attempt <= 5; attempt++ {
		again, err := analysis.Analyze(file)
		if err != nil {
			t.Fatalf("analysis %d: %v", attempt, err)
		}
		if len(again.Results) != len(first.Results) {
			t.Fatalf("analysis %d produced %d results, want %d", attempt, len(again.Results), len(first.Results))
		}
		for i := range first.Results {
			if got, want := describeBound(again.Results[i]), describeBound(first.Results[i]); got != want {
				t.Errorf("result %d differs on analysis %d: %s vs %s", i, attempt, got, want)
			}
			if again.Results[i].Reason != first.Results[i].Reason {
				t.Errorf("result %d reason differs on analysis %d", i, attempt)
			}
			if again.Results[i].Target != first.Results[i].Target {
				t.Errorf("result %d target differs on analysis %d", i, attempt)
			}
		}
	}
}

// TestConcurrentAnalysis covers concurrent use.
//
// Analyze keeps its state in one analyzer per call and never writes to the file it
// is given, so the same file may be analyzed from several goroutines at once.
func TestConcurrentAnalysis(t *testing.T) {
	const src = `package demo

func F(xs []int) int {
	n := len(xs)
	total := 0
	for i := 0; i < n; i++ {
		total += xs[i]
	}
	return total
}
`
	file := discoverSource(t, src)
	reference, err := analysis.Analyze(file)
	if err != nil {
		t.Fatalf("reference analysis: %v", err)
	}

	const goroutines = 8
	var wait sync.WaitGroup
	results := make([]analysis.Report, goroutines)
	errs := make([]error, goroutines)
	for i := 0; i < goroutines; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			results[i], errs[i] = analysis.Analyze(file)
		}()
	}
	wait.Wait()

	for i := range results {
		if errs[i] != nil {
			t.Fatalf("goroutine %d: %v", i, errs[i])
		}
		if len(results[i].Results) != len(reference.Results) {
			t.Fatalf("goroutine %d produced %d results, want %d",
				i, len(results[i].Results), len(reference.Results))
		}
		for j := range reference.Results {
			if describeBound(results[i].Results[j]) != describeBound(reference.Results[j]) {
				t.Errorf("goroutine %d result %d differs", i, j)
			}
		}
	}
}

// TestAnalysisDoesNotMutateItsInput covers preservation.
//
// Analysis is read-only: the snapshot bytes, the discovered nodes, and their
// order must survive a call untouched, and a second call must see the same tree.
func TestAnalysisDoesNotMutateItsInput(t *testing.T) {
	const src = `package demo

func F(xs []int) int {
	n := len(xs)
	return xs[n-1] + n
}
`
	data := []byte(src)
	file := syntax.Discover([]source.Snapshot{{Path: fixturePath, Data: data}})[0]
	nodesBefore := append([]*syntax.Node(nil), file.Nodes...)

	if _, err := analysis.Analyze(file); err != nil {
		t.Fatalf("analysis: %v", err)
	}

	if string(data) != src {
		t.Error("the snapshot bytes changed")
	}
	if len(file.Nodes) != len(nodesBefore) {
		t.Fatalf("the node count changed from %d to %d", len(nodesBefore), len(file.Nodes))
	}
	for i := range nodesBefore {
		if file.Nodes[i] != nodesBefore[i] {
			t.Errorf("node %d was replaced", i)
		}
	}
	if !file.Complete {
		t.Error("the discovery result stopped being complete")
	}
}

// TestAnalysisNeverTouchesTheFileSystem covers the absence of hidden work.
//
// Every fixture is analyzed under a path that does not exist. Discovery and
// analysis work from the snapshot bytes and the syntax tree alone, so a successful
// analysis from a nonexistent path is direct evidence that neither step opened a
// file. The unresolved import in the second fixture is the same evidence for
// dependency loading: it stays unresolved, so nothing fetched it.
func TestAnalysisNeverTouchesTheFileSystem(t *testing.T) {
	const src = `package demo

import "github.com/example/nope/nope"

func F(xs []int) int {
	n := len(xs)
	return n + nope.Value
}
`
	report, _ := analyzeSource(t, src)
	if !hasLimitation(report, "imports were not loaded") {
		t.Errorf("the import was resolved from somewhere: %v", report.Limitations)
	}
	for _, result := range report.Results {
		if result.Target == nil || !result.Target.Range.Valid() {
			t.Errorf("a result carries no physical range: %v", result.Reason)
		}
	}
}

// TestLimitationsAreAlwaysReported covers the requirement that the report keeps
// its type limitations visible even when some nodes resolve.
//
// The single-file assumption bounds every result, so it is always stated. A file
// with supported results still carries it.
func TestLimitationsAreAlwaysReported(t *testing.T) {
	const src = `package demo

func F(a, b int) int {
	return a + b
}
`
	report, _ := analyzeSource(t, src)
	if len(report.Limitations) == 0 {
		t.Fatal("the report states no limitations")
	}
	if !hasLimitation(report, "single-file") {
		t.Errorf("the report does not state the single-file assumption: %v", report.Limitations)
	}
	supported := 0
	for _, result := range report.Results {
		if result.Supported() {
			supported++
		}
	}
	if supported == 0 {
		t.Error("the fixture produced no supported result, so it does not test the requirement")
	}
}

// TestNoPackageWideCertaintyClaim covers the requirement that nothing claims a
// package-wide property.
//
// A file analyzed alone cannot say anything about the rest of its package, so no
// result may assert that. The single-file limitation is the report's statement of
// that limit, and a built-in claim is conditional rather than established.
func TestNoPackageWideCertaintyClaim(t *testing.T) {
	const src = `package demo

func F(xs []int) int {
	return len(xs)
}
`
	report, _ := analyzeSource(t, src)
	result := findResult(t, report, src, analysis.TargetExpression, "len(xs)")
	if result == nil {
		t.Fatal("the len call has no result")
	}
	if result.Time.Certainty != analysis.CertaintyConditional {
		t.Errorf("len is %v, want conditional", result.Time.Certainty)
	}
	if len(result.Time.Assumptions) == 0 {
		t.Error("a conditional bound lists no assumptions")
	}
	for _, assumption := range result.Time.Assumptions {
		if assumption == "" {
			t.Error("an assumption is empty")
		}
	}
}

// TestUnknownBoundCarriesNoEvidenceOrAssumptions keeps an unsupported result from
// looking half-supported.
func TestUnknownBoundCarriesNoEvidenceOrAssumptions(t *testing.T) {
	const src = `package demo

func F(xs []int) int {
	for range xs {
	}
	return 0
}
`
	report, _ := analyzeSource(t, src)
	for i, result := range report.Results {
		if result.Time.Supported() {
			continue
		}
		if len(result.Time.Assumptions) != 0 {
			t.Errorf("result %d is unknown but lists assumptions: %v", i, result.Time.Assumptions)
		}
		if result.Time.Expression != "" {
			t.Errorf("result %d is unknown but carries expression %q", i, result.Time.Expression)
		}
		if result.Time.Kind != analysis.Unknown {
			t.Errorf("result %d is unknown but its kind is %v", i, result.Time.Kind)
		}
	}
}

// TestTypeErrorsAreNotCheckerProse covers the requirement that the raw type
// checker's debug output is never passed off as an explanation.
//
// The report states what the problem means for the analysis and where it is, and
// it does not carry the checker's own wording through.
func TestTypeErrorsAreNotCheckerProse(t *testing.T) {
	const src = `package demo

func Bad(a int) string {
	return a + 1
}
`
	report, _ := analyzeSource(t, src)
	if len(report.TypeErrors) == 0 {
		t.Fatal("the report names no type error")
	}
	for _, typeError := range report.TypeErrors {
		// The checker's message for this fixture would name the mismatched types
		// and quote the operation. Neither may appear.
		for _, forbidden := range []string{"mismatched types", "invalid operation", "untyped string"} {
			if strings.Contains(typeError, forbidden) {
				t.Errorf("the type error carries the checker's prose %q: %s", forbidden, typeError)
			}
		}
		if !strings.Contains(typeError, "line ") {
			t.Errorf("the type error names no position: %s", typeError)
		}
	}
}

// parseFixture parses source into a plain syntax tree, without a discovery
// result.
func parseFixture(t *testing.T, src string) (*ast.File, error) {
	t.Helper()
	return parser.ParseFile(token.NewFileSet(), fixturePath, src, parser.SkipObjectResolution)
}

// TestTripCountsAreEstablishedForSupportedRangeLoops covers the positive cases of
// the loop rule and the fact that a count belongs to one loop only.
//
// Reasoning: each fixture ranges directly over a parameter of the function that
// holds it, and every statement of its body either completes or is a store of a
// computed scalar, so no path ends the traversal early. An empty body is the
// trivial case of the same rule: nothing in it can end the traversal either. The
// count is therefore
// the length that parameter held at range entry — established, scoped to one
// entry into the loop, and stated in the parameter's own name. The last two
// functions hold two loops each, which is what proves the fact is per loop entry and
// not per file: both are established, each in its own dimension, and neither is
// reported for the other or summed.
//
// Every fixture here also carries the loop's own inclusive time, because every one of
// them has a body the rules bound at Θ(1) per entry. The bound is asserted alongside
// the count and never read out of it: the two must state the same size in the same
// symbol, and the bound's growth class is the typed one rather than a rendered string.
//
// The parameter named n is the other half of that: the size symbol a count is stated
// in is n, but not when the source already uses n for the parameter itself, so that
// count is stated in m. The symbol is asserted separately from the definition, and
// the definition is expected to open with the same symbol, because a definition that
// named n = len(n) would be defining a letter by the very thing it means.
func TestTripCountsAreEstablishedForSupportedRangeLoops(t *testing.T) {
	const src = `package demo

func Sum(values []int) int {
	total := 0
	for _, v := range values {
		total += v
	}
	return total
}

func Count(xs []int) int {
	count := 0
	for range xs {
		count++
	}
	return count
}

func Empty(items []int) {
	for range items {
	}
}

func Index(xs []int, delta int) int {
	count := 0
	for i, v := range xs {
		count += i + v + delta
	}
	return count
}

type ids []int

func Named(values ids) int {
	total := 0
	for _, v := range values {
		total += v
	}
	return total
}

func Two(a []int, b []int) int {
	first := 0
	for _, v := range a {
		first += v
	}
	second := 0
	for _, v := range b {
		second += v
	}
	return first + second
}

func NamedN(n []int) int {
	total := 0
	for _, v := range n {
		total += v
	}
	return total
}
`
	report, _ := analyzeSource(t, src)
	for _, want := range []struct {
		anchor string
		name   string
	}{
		{"for _, v := range values {", "values"},
		{"for range xs {", "xs"},
		{"for range items {", "items"},
		{"for i, v := range xs {", "xs"},
		{"for _, v := range values {\n\t\ttotal += v\n\t}\n\treturn total\n}\n\nfunc Two", "values"},
		{"for _, v := range a {", "a"},
		{"for _, v := range b {", "b"},
		{"for _, v := range n {", "n"},
	} {
		result := findLoop(t, report, src, want.anchor)
		if result.Trips == nil {
			t.Errorf("%s: the loop carries no trip count", want.anchor)
			continue
		}
		if got := result.Trips.Dimension.Name; got != want.name {
			t.Errorf("%s: dimension = %q, want %q", want.anchor, got, want.name)
		}
		symbol := "n"
		if want.name == "n" {
			symbol = "m"
		}
		if got := result.Trips.Dimension.Symbol; got != symbol {
			t.Errorf("%s: symbol = %q, want %q", want.anchor, got, symbol)
		}
		if got := result.Trips.Dimension.Definition; got != symbol+" = len("+want.name+")" {
			t.Errorf("%s: definition = %q", want.anchor, got)
		}
		if result.Trips.Scope != "per entry into this loop" {
			t.Errorf("%s: scope = %q", want.anchor, result.Trips.Scope)
		}
		if result.Trips.Certainty != analysis.CertaintyEstablished {
			t.Errorf("%s: certainty = %v, want established", want.anchor, result.Trips.Certainty)
		}
		if len(result.Trips.Evidence) == 0 {
			t.Errorf("%s: the trip count carries no evidence", want.anchor)
		}
		// The loop's inclusive time is established here too, and it states the same
		// size in the same symbol as the count does.
		if !result.Supported() {
			t.Errorf("%s: the loop reports no bound", want.anchor)
			continue
		}
		if result.Time.Growth != analysis.GrowthLinear {
			t.Errorf("%s: growth = %d, want the linear class", want.anchor, result.Time.Growth)
		}
		if got, wantBound := result.Time.Expression, "1 + "+symbol; got != wantBound {
			t.Errorf("%s: expression = %q, want %q", want.anchor, got, wantBound)
		}
		if result.Time.Dimension != result.Trips.Dimension {
			t.Errorf("%s: bound dimension %+v differs from the count's %+v",
				want.anchor, result.Time.Dimension, result.Trips.Dimension)
		}
		if result.Time.Certainty != analysis.CertaintyEstablished {
			t.Errorf("%s: bound certainty = %v, want established", want.anchor, result.Time.Certainty)
		}
		if len(result.Time.Evidence) == 0 || len(result.Time.Assumptions) != 0 {
			t.Errorf("%s: bound evidence %+v or assumptions %+v are not what an established bound carries",
				want.anchor, result.Time.Evidence, result.Time.Assumptions)
		}
	}
}

// findLoop resolves a source anchor to the range statement's result.
//
// A range statement is reported as the statement kind it is, so the lookup names that
// kind and finds the loop by its own source anchor.
func findLoop(t *testing.T, report analysis.Report, src, anchor string) analysis.Result {
	t.Helper()
	result := findResult(t, report, src, analysis.TargetStatement, anchor)
	if result == nil {
		t.Fatalf("no statement result begins with %q", anchor)
	}
	return *result
}

// TestTripCountsAreRefusedForUnsupportedEvidence covers the negatives.
//
// Reasoning: every fixture below is a range loop whose shape, body, or enclosing
// declaration the rule does not cover, so each reports no count. The list is
// deliberately broad because the rule's conservatism is its acceptance criterion: a
// count is refused for a ranged expression that is not one of the enclosing
// declaration's own slice parameters, for every container that is not a slice, for a
// slice whose elements are not fixed-width scalars, for a body that could end early,
// block, panic, or write to the loop's own iteration variables, for a header that
// assigns to existing storage, for a store into storage the declaration does not own,
// and for a variable that merely shares a name.
//
// The scope refusals are the ones that are not about the loop's own shape at all: a
// loop inside a function literal, inside a conditional, or inside another loop is not
// a direct statement of the enclosing declaration's body; a generic function and a
// method with a generic receiver state nothing however plain the loop looks; and a
// declaration the checker reported a problem anywhere in has evidence this analysis
// cannot call complete, which refuses the count for the whole declaration and not
// only for the faulty statement.
//
// The identity cases are the rest: a shadowing local is a distinct object from the
// parameter it is named after, and a closure's parameter is not the enclosing
// function's, so neither may be read as the other's.
func TestTripCountsAreRefusedForUnsupportedEvidence(t *testing.T) {
	const src = `package demo

func OverLocal(values []int) int {
	slice := values[:2]
	total := 0
	for _, v := range slice {
		total += v
	}
	return total
}

func OverCall(values []int) int {
	total := 0
	for _, v := range copyOf(values) {
		total += v
	}
	return total
}

func copyOf(values []int) []int { return values }

func OverField(box box) int {
	total := 0
	for _, v := range box.items {
		total += v
	}
	return total
}

type box struct{ items []int }

func OverArray(values [4]int) int {
	total := 0
	for _, v := range values {
		total += v
	}
	return total
}

func OverPointer(values *[4]int) int {
	total := 0
	for _, v := range values {
		total += v
	}
	return total
}

func OverMap(values map[int]int) int {
	total := 0
	for _, v := range values {
		total += v
	}
	return total
}

func OverString(values string) int {
	total := 0
	for _, v := range values {
		total += int(v)
	}
	return total
}

func OverChan(values chan int) int {
	total := 0
	for range values {
		total++
	}
	return total
}

func OverInteger(values int) int {
	total := 0
	for range values {
		total++
	}
	return total
}

func OverFunc(values func()) int {
	total := 0
	for range values {
		total++
	}
	return total
}

func OverPackage() int {
	total := 0
	for _, v := range shared {
		total += v
	}
	return total
}

var shared = []int{1, 2}

func AssignHeader(values []int) int {
	total := 0
	for _, total = range values {
		total += 1
	}
	return total
}

func Shadowed(values []int) int {
	total := 0
	for _, total := range values {
		total += 1
	}
	return total
}

func EarlyReturn(values []int) int {
	total := 0
	for _, v := range values {
		if v == 0 {
			return total
		}
		total += v
	}
	return total
}

func EarlyBreak(values []int) int {
	total := 0
	for _, v := range values {
		if v == 0 {
			break
		}
		total += v
	}
	return total
}

func CallsInBody(values []int) int {
	total := 0
	for _, v := range values {
		total += copyOf(v[:1])[0]
	}
	return total
}

func IndexesInBody(values []int) int {
	total := 0
	for i, v := range values {
		total += values[i+1] + v
	}
	return total
}

func DividesInBody(values []int) int {
	total := 0
	for _, v := range values {
		total += v / 2
	}
	return total
}

func ShiftsInBody(values []int) int {
	total := 0
	for _, v := range values {
		total += v << 1
	}
	return total
}

func NestedLoops(outer []int, inner []int) int {
	total := 0
	for _, o := range outer {
		for _, i := range inner {
			total += o + i
			if total > 0 {
				continue
			}
		}
	}
	return total
}

func ClosuresInBody(values []int) int {
	total := 0
	for _, v := range values {
		run := func() int { return v }
		total += run()
	}
	return total
}

func InClosure(values []int) int {
	total := 0
	run := func(more []int) int {
		sum := 0
		for _, v := range more {
			if v == 0 {
				continue
			}
			sum += v
		}
		return sum
	}
	total = run(values)
	return total
}

func ClosureBody(values []int) int {
	total := 0
	run := func(more []int) int {
		sum := 0
		for _, v := range more {
			sum += v
		}
		return sum
	}
	total = run(values)
	return total
}

func Generic[T any](values []int) int {
	total := 0
	for _, v := range values {
		total += v
	}
	return total
}

func IllTyped(values []int) int {
	total := 0
	for _, v := range values {
		total += missing
	}
	return total
}

func WritesIntoIterationVariable(xs []int) {
	for _, v := range xs {
		v--
	}
}

func OverStrings(xs []string) int {
	total := 0
	for range xs {
		total++
	}
	return total
}

func OverInterfaces(xs []any) int {
	total := 0
	for range xs {
		total++
	}
	return total
}

func OverUnresolved(xs []Missing) int {
	total := 0
	for range xs {
		total++
	}
	return total
}

func Nested(xs []int) int {
	inner := 0
	for range xs {
		for range xs {
			inner++
		}
	}
	return inner
}

func InConditional(xs []int) int {
	total := 0
	if len(xs) > 0 {
		for range xs {
			total++
		}
	}
	return total
}

func InLiteral(xs []int) int {
	total := 0
	_ = func() int {
		count := 0
		for range xs {
			count++
		}
		return count
	}
	return total
}

type generic[T any] struct{}

func (b generic[T]) Walk(xs []int) int {
	total := 0
	for range xs {
		total++
	}
	return total
}

func AssignmentForm(xs []int) int {
	index := 0
	for index = range xs {
		_ = index
	}
	return index
}

func EvidenceGap(xs []int) int {
	total := 0
	for range xs {
		total++
	}
	var broken int = "bad"
	_ = broken
	return total
}

func GlobalCount(xs []int) int {
	for range xs {
		shared2++
	}
	return shared2
}

var shared2 int
`
	report, _ := analyzeSource(t, src)
	loops := 0
	for _, result := range report.Results {
		if _, isRange := result.Target.Node.(*ast.RangeStmt); !isRange {
			continue
		}
		loops++
		if result.Trips != nil {
			t.Errorf("the loop at line %d states a trip count it does not support: %+v",
				result.Target.Range.Start.Line, *result.Trips)
		}
	}
	if loops != 38 {
		t.Errorf("%d loop results were reported; the fixture holds 38 loops", loops)
	}
	// The closure's own loop is refused, and so is the closure's parameter: the
	// count is never inferred for a different function.
	for _, result := range report.Results {
		if result.Kind == analysis.TargetClosure && result.Trips != nil {
			t.Errorf("the closure at line %d states a trip count", result.Target.Range.Start.Line)
		}
	}
}

// TestTripCountsAreRefusedForGenericReceivers covers the receiver refusal on its own.
//
// Reasoning: the rule counts a loop in a non-generic declaration, and a pointer
// receiver over a generic type is exactly as generic as the value form — the checker
// resolves `func (b *Box[T])` to a pointer to a type that declares a type parameter,
// so the declaration's cost depends on type arguments this analysis never sees. Each
// method below holds a loop of the very shape the rule does prove, and no count is
// stated for any of them.
//
// The positive case is the same rule with the pointer kept: `func (b *Plain)` resolves
// to a pointer to an ordinary named type, which is the receiver form the rule admits,
// so its loop is counted. The point of pairing the two in one file is that the
// pointer is not what is being refused, and the unwrapping is what tells the generic
// from the ordinary rather than a blanket refusal of pointers.
func TestTripCountsAreRefusedForGenericReceivers(t *testing.T) {
	const src = `package demo

type Box[T any] struct{}

func (b *Box[T]) Walk(xs []int) int {
	total := 0
	for _, v := range xs {
		total += v + 1
	}
	return total
}

type Pair[T, U any] struct{}

func (b *Pair[T, U]) Walk(xs []int) int {
	total := 0
	for _, v := range xs {
		total += v + 2
	}
	return total
}

type BoxByValue[T any] struct{}

func (b BoxByValue[T]) Walk(xs []int) int {
	total := 0
	for _, v := range xs {
		total += v + 3
	}
	return total
}

type Plain struct{}

func (p *Plain) Walk(xs []int) int {
	total := 0
	for _, v := range xs {
		total += v + 4
	}
	return total
}
`
	report, _ := analyzeSource(t, src)
	// Every loop in the fixture is of the shape the rule proves, so the only thing
	// that can separate them is the receiver: the three generic ones state no count
	// and the ordinary pointer receiver does. Each loop is resolved by the literal
	// that makes its own body distinct, because all four range over a parameter of
	// the same name.
	for _, want := range []struct {
		anchor string
		count  bool
	}{
		{"total += v + 1", false},
		{"total += v + 2", false},
		{"total += v + 3", false},
		{"total += v + 4", true},
	} {
		// Each anchor sits in the loop's own body, and the loop is the statement
		// whose range holds it: the four bodies differ only in the constant they
		// add, which is what makes each one its own loop and nothing else.
		loop := enclosingLoop(t, report, src, want.anchor)
		if loop.Trips == nil {
			if want.count {
				t.Errorf("%s: the ordinary pointer receiver's loop carries no count", want.anchor)
			}
			continue
		}
		if !want.count {
			t.Errorf("%s: the loop states a trip count its generic receiver does not support: %+v",
				want.anchor, *loop.Trips)
			continue
		}
		if loop.Trips.Dimension.Name != "xs" || loop.Trips.Dimension.Symbol != "n" ||
			loop.Trips.Dimension.Definition != "n = len(xs)" {
			t.Errorf("%s: count = %+v", want.anchor, *loop.Trips)
		}
	}
}

// enclosingLoop returns the range statement whose physical range holds a source
// anchor.
//
// The lookup is by position rather than by text: an anchor inside a body belongs to
// the loop that encloses it, which is what a fixture holding several loops of the
// same shape needs. A result whose range does not hold the anchor is not that
// loop's.
func enclosingLoop(t *testing.T, report analysis.Report, src, anchor string) analysis.Result {
	t.Helper()
	line, _ := positionOf(t, src, anchor)
	for _, result := range report.Results {
		if _, isRange := result.Target.Node.(*ast.RangeStmt); !isRange {
			continue
		}
		if result.Target.Range.Start.Line < line && line <= result.Target.Range.End.Line {
			return result
		}
	}
	t.Fatalf("no range statement holds the anchor %q", anchor)
	return analysis.Result{}
}

// TestTripCountSymbolYieldsWhenTheParameterIsNamedN covers the dimension symbol.
//
// Reasoning: a body count is stated in the size symbol n, so a parameter that is
// itself named n has to be stated in a different one — otherwise `func F(n []int)`
// would report a definition that says n is the length of n, while the loop's body
// reads n as the slice. The count therefore carries m, the definition is built from
// that carried symbol and the parameter's own name, and the evidence that names the
// length uses the same letter as the definition rather than the default one.
func TestTripCountSymbolYieldsWhenTheParameterIsNamedN(t *testing.T) {
	const src = `package demo

func F(n []int) int {
	total := 0
	for _, v := range n {
		total += v
	}
	return total
}
`
	report, _ := analyzeSource(t, src)
	loop := findLoop(t, report, src, "for _, v := range n {")
	if loop.Trips == nil {
		t.Fatal("the loop carries no count")
	}
	dimension := loop.Trips.Dimension
	if dimension.Name != "n" || dimension.Symbol != "m" || dimension.Definition != "m = len(n)" {
		t.Errorf("dimension = %q %q %q, want n, m, m = len(n)",
			dimension.Name, dimension.Symbol, dimension.Definition)
	}
	// The evidence states the same fact as the definition, in the same symbol, and
	// the default symbol does not appear anywhere it could be mistaken for the size.
	found := false
	for _, clause := range loop.Trips.Evidence {
		if strings.Contains(clause, "m is the length the slice held at range entry") {
			found = true
		}
		if strings.Contains(clause, "n is the length the slice held at range entry") {
			t.Errorf("the evidence states the default symbol while the definition states m: %q", clause)
		}
	}
	if !found {
		t.Error("the evidence never names the size symbol the definition uses")
	}
}

// TestBodyCountsAreNeverMultipliedIntoStatements covers the rule that a count stays
// a count: no statement's own result is scaled by the number of times its enclosing
// loop is entered.
//
// Reasoning: the accumulator inside the loop body runs once per element, and its own
// result is still the per-execution Θ(1) it always was. A report that folded the loop
// into its statements would render the accumulator as Θ(n) per execution and double
// count the traversal — once in the statement and once in the loop's bound. So the
// accumulator keeps its ordinary result, the loop is the only target carrying a
// count, and the only targets carrying a growing bound are the loop and the
// declaration that lifts it.
func TestBodyCountsAreNeverMultipliedIntoStatements(t *testing.T) {
	const src = `package demo

func Sum(values []int) int {
	total := 0
	for _, v := range values {
		total += v
	}
	return total
}
`
	report, _ := analyzeSource(t, src)
	counted := 0
	growing := 0
	for _, result := range report.Results {
		if result.Trips != nil {
			counted++
			if result.Kind != analysis.TargetStatement {
				t.Errorf("a %v carries a count, which belongs to a range statement", result.Kind)
			}
			if result.Trips.Scope != "per entry into this loop" ||
				result.Trips.Dimension.Definition != "n = len(values)" {
				t.Errorf("count = %+v", *result.Trips)
			}
		}
		if result.Supported() && result.Time.Growth == analysis.GrowthLinear {
			growing++
		}
	}
	if counted != 1 {
		t.Errorf("%d counts reported, want 1", counted)
	}
	// Exactly two targets grow: the loop itself and the declaration that lifts it.
	// Nothing inside the body does.
	if growing != 2 {
		t.Errorf("%d results report a growing bound, want 2", growing)
	}
	// The accumulator's own per-execution result is the ordinary assignment result,
	// unchanged by the count that sits above it.
	assignment := findResult(t, report, src, analysis.TargetStatement, "total += v")
	if assignment == nil {
		t.Fatal("no result for the accumulating statement")
	}
	if got := describeBound(*assignment); got != establishedBound {
		t.Errorf("total += v reports %s, want %s", got, establishedBound)
	}
	if assignment.Trips != nil {
		t.Errorf("the assignment carries a count, which belongs to the loop")
	}
	result := findResult(t, report, src, analysis.TargetFunction, "func Sum")
	if result == nil {
		t.Fatal("no result for Sum")
	}
	if result.Time.Growth != analysis.GrowthLinear {
		t.Errorf("Sum reports growth %d, want the linear class", result.Time.Growth)
	}
	if result.Trips != nil {
		t.Errorf("Sum carries a count, which belongs to the loop")
	}
}

// TestTripCountsAreReasonedPerDeclaration covers the file's other declarations.
//
// Reasoning: the checker reports a problem inside Broken, and that is exactly the
// evidence this rule refuses to state a count on. Healthy sits in the same file and
// holds a loop of the same supported shape with no fault anywhere in it, so its count
// stands: the refusal is scoped to the declaration the problem is in rather than to
// the file, and a count is reasoned about one declaration at a time.
func TestTripCountsAreReasonedPerDeclaration(t *testing.T) {
	const src = `package demo

func Broken(xs []int) {
	for _, x := range xs {
		_ = x
	}
	var broken int = "bad"
	_ = broken
}

func Healthy(xs []int) int {
	total := 0
	for _, x := range xs {
		total += x
	}
	return total
}
`
	report, _ := analyzeSource(t, src)
	if !report.IllTyped {
		t.Fatal("the fixture is not ill typed, so it proves nothing about a faulty declaration")
	}
	counted := 0
	for _, result := range report.Results {
		if result.Trips == nil {
			continue
		}
		counted++
	}
	if counted != 1 {
		t.Errorf("%d counts reported, want the healthy declaration's loop alone", counted)
	}
	// The one count is the healthy loop's, resolved by its own source anchor rather
	// than by a line number.
	healthy := findLoop(t, report, src, "for _, x := range xs {\n\t\ttotal += x")
	if healthy.Trips == nil {
		t.Error("the healthy declaration's loop carries no count")
	}
	broken := findLoop(t, report, src, "for _, x := range xs {\n\t\t_ = x")
	if broken.Trips != nil {
		t.Error("the faulty declaration's loop carries a count")
	}
}
