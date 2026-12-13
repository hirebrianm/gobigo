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

	index := map[*syntax.Node]int{}
	for i, node := range file.Nodes {
		if _, seen := index[node]; !seen {
			index[node] = i
		}
	}
	previous := -1
	for i, result := range report.Results {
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
	for i, result := range report.Results {
		if result.Target == nil {
			t.Fatalf("result %d has no target", i)
		}
		found := false
		for _, node := range file.Nodes {
			if node == result.Target {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("result %d names a node that is not in the discovery result", i)
		}
	}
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
