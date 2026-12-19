package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// The fixtures in this file are the shapes an independent review found the rules
// reporting a bound for when they should not, and the ordinary work that must
// keep its bound. Each test states the reasoning the expectation comes from.

// TestStoreDestinationsNeedSupportedOperands covers the assignment and
// increment/decrement targets that are not storage the rules can account for.
//
// Reasoning: a store is constant only when the whole target is accounted for. A
// map entry depends on hashing and a possible grow, an index reached through a
// call performs work whose cost is unknown, a call result is not a value
// reference, a channel receive waits for a peer, an address is a pointer, and
// copying a whole block copies more than its type's width describes. None of
// those is Θ(1) on the strength of the target's type alone, so every one of these
// statements must be unknown.
func TestStoreDestinationsNeedSupportedOperands(t *testing.T) {
	const src = `package demo

type Point struct{ x int }

func slice() []int { return nil }

func point() Point { return Point{} }

func Store(s string, m map[string]int, xs []int, ch chan int) {
	m[s] = 0
	m[s]++
	xs[slice()] = 1
	xs[slice()]++
	slice()[0] += 1
	point().x = 1
	xs[<-ch] = 1
	count := 0
	_ = &count
}

func CopyBlocks(xs [][512]int, out [][512]int) {
	out[0] = xs[0]
}
`
	report, _ := analyzeSource(t, src)
	unsupportedAnchors := []string{
		"m[s] = 0", "m[s]++", "xs[slice()] = 1", "xs[slice()]++",
		"slice()[0] += 1", "point().x = 1", "xs[<-ch] = 1", "_ = &count", "out[0] = xs[0]",
	}
	for _, anchor := range unsupportedAnchors {
		result := findByAnchor(t, report, src, anchor)
		if result == nil {
			t.Errorf("no result for %q", anchor)
			continue
		}
		if result.Time.Supported() {
			t.Errorf("%q is supported: %s (%s)", anchor, describeBound(*result), result.Reason)
		}
		if result.Reason == "" {
			t.Errorf("%q has no reason", anchor)
		}
	}

	// Ordinary scalar stores keep their bound: an index into a slice with a
	// constant index, a field of a resolved receiver, and a local counter are all
	// fixed-width storage the rules account for completely.
	const supported = `package demo

type Point struct{ x int }

func Load(xs []int, p *Point) {
	xs[0] = 1
	xs[0]++
	p.x = 1
	count := 2
	count++
	count--
	_ = count
}
`
	loaded, _ := analyzeSource(t, supported)
	function := findResult(t, loaded, supported, analysis.TargetFunction, "func Load")
	if function == nil {
		t.Fatal("the function has no result")
	}
	if !function.Supported() {
		t.Errorf("the ordinary stores were not classified: %s (%s)",
			describeBound(*function), function.Reason)
	}
	for _, anchor := range []string{"xs[0] = 1", "xs[0]++", "p.x = 1", "count++", "count--"} {
		result := findByAnchor(t, loaded, supported, anchor)
		if result == nil {
			t.Errorf("no result for %q", anchor)
			continue
		}
		if !result.Supported() || result.Time.Certainty != analysis.CertaintyEstablished {
			t.Errorf("%q is %s: %s", anchor, describeBound(*result), result.Reason)
		}
	}
}

// TestReturnResultsMustBeScalars covers the returns whose value or declared
// result is outside the scalar subset, and the one slice element return the
// element rule now proves.
//
// Reasoning: a return copies what it hands back into the caller, so both the
// returned expression and the enclosing signature decide the cost. Returning an
// array element copies the array, an address is a pointer, an interface value
// describes storage this file cannot bound, and a bare return from a function
// whose named result is an array still hands the array back. An implicit
// conversion does not make any of them constant. A slice element is the
// exception: it is one fixed-size descriptor of storage the parameter already
// names, so its declaration and its sole return are established with no
// assumptions.
func TestReturnResultsMustBeScalars(t *testing.T) {
	const src = `package demo

func A(xs [][512]int) [512]int { return xs[0] }

func B(xs []int) *int { return &xs[0] }

func C(x int) any { return x }

func D() (n [4]int) { return }
`
	report, _ := analyzeSource(t, src)
	for _, anchor := range []string{
		"func A", "func B", "func C", "func D",
		"return xs[0] }", "return &xs[0]", "return x }", "return }",
	} {
		result := findByAnchor(t, report, src, anchor)
		if result == nil {
			t.Errorf("no result for %q", anchor)
			continue
		}
		if result.Time.Supported() {
			t.Errorf("%q is supported: %s (%s)", anchor, describeBound(*result), result.Reason)
		}
		if result.Reason == "" {
			t.Errorf("%q has no reason", anchor)
		}
	}

	// The slice element return is proved rather than refused: xs[0] copies one
	// fixed-size descriptor of storage the parameter already names. It gets its
	// own fixture so its return cannot be confused with A's array element, and
	// its declaration and its sole return are each established with no
	// assumptions and no space.
	const sliceElement = `package demo

func E(xs [][]int) []int { return xs[0] }
`
	proved, _ := analyzeSource(t, sliceElement)
	if proved.IllTyped {
		t.Fatalf("the fixture is ill typed: %v", proved.TypeErrors)
	}
	for _, target := range []struct {
		kind   analysis.TargetKind
		anchor string
	}{
		{analysis.TargetFunction, "func E"},
		{analysis.TargetStatement, "return xs[0]"},
	} {
		result := findResult(t, proved, sliceElement, target.kind, target.anchor)
		if result == nil {
			t.Errorf("no %v result for %q", target.kind, target.anchor)
			continue
		}
		if !result.Supported() || result.Time.Certainty != analysis.CertaintyEstablished {
			t.Errorf("%q is %s, want %s: %s", target.anchor, describeBound(*result),
				establishedBound, result.Reason)
		}
		if len(result.Time.Assumptions) != 0 {
			t.Errorf("%q lists assumptions: %v", target.anchor, result.Time.Assumptions)
		}
		if result.Space != nil {
			t.Errorf("%q carries a space measure: %+v", target.anchor, result.Space)
		}
	}

	// A scalar signature still classifies, so the rule is narrow rather than a
	// blanket rejection of returns. The parenthesized signature and the two
	// aliases cover the shapes a declared result type takes: a name the checker
	// resolved in this file, and a name that is an alias for a scalar.
	const supported = `package demo

type Count = int

type Numbers = []int

func F(a Count) Count { return a + 1 }

func G(xs Numbers) int { return len(xs) }

func P(a int) (n (int)) { return a }
`
	classified, _ := analyzeSource(t, supported)
	for _, expected := range []struct {
		anchor    string
		certainty analysis.Certainty
	}{
		{"func F", analysis.CertaintyEstablished},
		{"return a + 1", analysis.CertaintyEstablished},
		{"func G", analysis.CertaintyConditional},
		{"return len(xs)", analysis.CertaintyConditional},
		{"func P", analysis.CertaintyEstablished},
	} {
		result := findByAnchor(t, classified, supported, expected.anchor)
		if result == nil {
			t.Errorf("no result for %q", expected.anchor)
			continue
		}
		if !result.Supported() {
			t.Errorf("%q is not supported: %s", expected.anchor, result.Reason)
			continue
		}
		if result.Time.Certainty != expected.certainty {
			t.Errorf("%q is %v, want %v: %s", expected.anchor, result.Time.Certainty,
				expected.certainty, result.Reason)
		}
	}
}

// TestImportedResultTypeIsNotTrusted covers a declared result type that comes
// from an import this analysis does not load.
//
// Reasoning: the type's definition lives in a package nobody read, so what it
// holds is not established here. The returned constant is supported on its own,
// so the signature is what decides, and it may well be a scalar — but "may well
// be" is not evidence, and the rules fail closed rather than guess at a width.
func TestImportedResultTypeIsNotTrusted(t *testing.T) {
	const src = `package demo

import "time"

func D() time.Duration { return 0 }
`
	report, _ := analyzeSource(t, src)
	function := findResult(t, report, src, analysis.TargetFunction, "func D")
	if function == nil {
		t.Fatal("the function has no result")
	}
	if function.Time.Supported() {
		t.Errorf("an unresolved result type was classified: %s (%s)",
			describeBound(*function), function.Reason)
	}
	if !strings.Contains(function.Reason, "cannot resolve") {
		t.Errorf("the reason does not say what is unresolved: %s", function.Reason)
	}
}

// TestNestedReturnsUseTheirOwnFunction covers a return the traversal reaches
// through a branch, inside a nested closure, and in a function whose named result
// is an array.
//
// Reasoning: a return is judged against the innermost function that lexically
// holds it, however deeply it is nested. The two returns in Nested are per
// execution of a supported scalar read, the closure's return is judged against
// the closure's own signature, and the bare return in Aggregate hands an array
// back, so it is not constant even though it evaluates nothing.
func TestNestedReturnsUseTheirOwnFunction(t *testing.T) {
	const src = `package demo

func Nested(xs []int) int {
	if len(xs) > 0 {
		return xs[0]
	}
	return 0
}

func Closure() int {
	f := func() int { return 1 }
	return f()
}

func Aggregate() (n [4]int) {
	return
}
`
	report, _ := analyzeSource(t, src)
	for _, expected := range []struct {
		anchor    string
		supported bool
		reason    string
	}{
		{anchor: "return xs[0]", supported: true},
		{anchor: "return 0", supported: true},
		{anchor: "return 1", supported: true},
		{anchor: "return\n}", supported: false, reason: "the declared result type is a slice or array"},
	} {
		result := findByAnchor(t, report, src, expected.anchor)
		if result == nil {
			t.Errorf("no result for %q", expected.anchor)
			continue
		}
		if result.Time.Supported() != expected.supported {
			t.Errorf("%q is %s, want supported=%v: %s", expected.anchor, describeBound(*result),
				expected.supported, result.Reason)
		}
		if expected.reason != "" && !strings.Contains(result.Reason, expected.reason) {
			t.Errorf("%q reason %q does not contain %q", expected.anchor, result.Reason, expected.reason)
		}
	}
}

// TestConditionalIndexOperandsPropagate covers an index whose evaluation depends
// on a built-in.
//
// Reasoning: evaluating xs[len(ys)] evaluates len(ys), and evaluating
// xs[0] = len(ys) evaluates len(ys) on the right. Both therefore carry the
// built-in's assumption rather than dropping it, which is what keeps a
// conditional part from becoming an established whole.
func TestConditionalIndexOperandsPropagate(t *testing.T) {
	const src = `package demo

func Mixed(xs []int, ys []int) {
	xs[len(ys)] = 1
	xs[0] = len(ys)
}
`
	report, _ := analyzeSource(t, src)
	function := findResult(t, report, src, analysis.TargetFunction, "func Mixed")
	if function == nil {
		t.Fatal("the function has no result")
	}
	if function.Time.Certainty != analysis.CertaintyConditional {
		t.Errorf("the function is %v, want conditional: %s", function.Time.Certainty, function.Reason)
	}
	for _, anchor := range []string{"xs[len(ys)] = 1", "xs[0] = len(ys)"} {
		result := findByAnchor(t, report, src, anchor)
		if result == nil {
			t.Errorf("no result for %q", anchor)
			continue
		}
		if result.Time.Certainty != analysis.CertaintyConditional {
			t.Errorf("%q is %v, want conditional: %s", anchor, result.Time.Certainty, result.Reason)
		}
		if len(result.Time.Assumptions) == 0 {
			t.Errorf("%q is conditional but lists no assumptions", anchor)
		}
	}
}

// TestUnrelatedLenParameterStaysConditional covers a package that declares a
// function whose parameter is named len.
//
// Reasoning: the parameter's scope is that one function, so len(a) in a sibling
// function still resolves to the predeclared built-in. The checker's resolution
// is authoritative within this file, but the file is not the package: a
// declaration in a sibling file could still shadow len, so the claim stays
// conditional and never established.
func TestUnrelatedLenParameterStaysConditional(t *testing.T) {
	const src = `package demo

func G(len int) {}

func F(a []int) int { return len(a) }
`
	report, _ := analyzeSource(t, src)
	for _, anchor := range []string{"func F", "return len(a)", "len(a)"} {
		result := findByAnchor(t, report, src, anchor)
		if result == nil {
			t.Errorf("no result for %q", anchor)
			continue
		}
		if !result.Supported() {
			t.Errorf("%q is not supported: %s", anchor, result.Reason)
			continue
		}
		if result.Time.Certainty != analysis.CertaintyConditional {
			t.Errorf("%q is %v, want conditional: %s", anchor, result.Time.Certainty, result.Reason)
		}
		if len(result.Time.Assumptions) == 0 {
			t.Errorf("%q is conditional but lists no assumptions", anchor)
		}
	}
}

// TestFileLevelLenShadowIsUnknown covers a package-level declaration of len in
// the analyzed file itself.
//
// Reasoning: this file is where the checker resolved the name, so the resolution
// is visible here: len is the package's own function, not the built-in, and the
// call is an ordinary call whose cost belongs to a callee this analysis does not
// read.
func TestFileLevelLenShadowIsUnknown(t *testing.T) {
	const src = `package demo

func len(a []int) int { return 0 }

func F(a []int) int { return len(a) }
`
	report, _ := analyzeSource(t, src)
	function := findResult(t, report, src, analysis.TargetFunction, "func F")
	if function == nil {
		t.Fatal("the function has no result")
	}
	if function.Time.Supported() {
		t.Errorf("the shadowed declaration is supported: %s", describeBound(*function))
	}
	if !strings.Contains(function.Reason, "len") {
		t.Errorf("the reason does not name the shadowed identifier: %s", function.Reason)
	}
}

// TestRawStringImportPathIsUnquoted covers an import written as a raw string.
//
// Reasoning: the path in the syntax tree is a literal, quotes included. Stripping
// only double quotes would report the raw form with its backticks, and a
// limitation a reader cannot match against an import statement is not evidence.
func TestRawStringImportPathIsUnquoted(t *testing.T) {
	const src = "package demo\n\nimport `fmt`\n\nfunc F() {}\n"
	report, _ := analyzeSource(t, src)
	joined := strings.Join(report.Limitations, "\n")
	if !strings.Contains(joined, "fmt") {
		t.Fatalf("the limitation does not name the import: %v", report.Limitations)
	}
	if strings.Contains(joined, "`") || strings.Contains(joined, `\"`) {
		t.Errorf("the limitation still carries the literal's quotes: %v", report.Limitations)
	}
}

// TestDiagnosticPositionsArePhysical covers a fixture with a //line directive.
//
// Reasoning: the directive tells the compiler to treat the following code as
// living elsewhere, and an adjusted position would report the logical line — a
// line this three-line fixture does not have. A diagnostic must name where the
// problem physically is, because that is the only position a reader can act on.
func TestDiagnosticPositionsArePhysical(t *testing.T) {
	const src = `package demo

//line ghost.go:500:2
func Bad(a int) int {
	sum := a * 2
	sum := sum + 1
	return sum
}
`
	report, _ := analyzeSource(t, src)
	if !report.IllTyped {
		t.Fatal("the fixture is meant to be ill typed")
	}
	if len(report.TypeErrors) != 1 {
		t.Fatalf("got %d type errors, want 1: %v", len(report.TypeErrors), report.TypeErrors)
	}
	if strings.Contains(report.TypeErrors[0], "500") {
		t.Errorf("the diagnostic carries the logical line: %q", report.TypeErrors[0])
	}
	if !hasPosition(report.TypeErrors[0], "line 6") {
		t.Errorf("the diagnostic does not name the physical line: %q", report.TypeErrors[0])
	}
}

// TestWideExpressionReasonsStayCompact covers a very wide unsupported
// expression.
//
// Reasoning: an expression of hundreds of terms has hundreds of unsupported
// parts, and a reason that named every one of them would grow with the expression
// instead of describing it — the report would carry hundreds of kilobytes of
// repeated explanation for one root cause. The root cause is named once, with
// brief parent context, and the rest is counted.
func TestWideExpressionReasonsStayCompact(t *testing.T) {
	half := measureReasons(t, 200)
	whole := measureReasons(t, 400)

	if whole.longest > 512 {
		t.Errorf("the longest reason is %d bytes: %s", whole.longest, whole.longestText)
	}
	// Doubling the expression must not more than double the explanation: a reason
	// that carried its descendants' reasons would grow with the square of the
	// width.
	if whole.total > 3*half.total {
		t.Errorf("reasons grew superlinearly: %d bytes for 400 terms, %d for 200",
			whole.total, half.total)
	}
	if whole.results < 400 {
		t.Errorf("got %d results, want at least 400", whole.results)
	}

	big := findByAnchor(t, whole.report, whole.source, "func Big")
	if big == nil {
		t.Fatal("the function has no result")
	}
	if big.Time.Supported() {
		t.Errorf("the wide expression is supported: %s", describeBound(*big))
	}
	if count := strings.Count(big.Reason, "call to g"); count != 1 {
		t.Errorf("the root cause is named %d times: %s", count, big.Reason)
	}
}

// TestVarDeclarationsInsideBodiesNeedSupportedStorage covers var declarations
// inside a function body.
//
// An array has a fixed length, but the rule only covers scalar stores.
// Arrays, slices and maps all fall outside it, even with no initializer.
func TestVarDeclarationsInsideBodiesNeedSupportedStorage(t *testing.T) {
	const src = `package demo

func Declarations() {
	var block [512]int
	var header []int
	var table map[string]int
	_, _, _ = block, header, table
}
`
	report, _ := analyzeSource(t, src)
	for _, anchor := range []string{"var block [512]int", "var header []int", "var table map[string]int"} {
		result := findByAnchor(t, report, src, anchor)
		if result == nil {
			t.Errorf("no result for %q", anchor)
			continue
		}
		if result.Time.Supported() {
			t.Errorf("%q is supported: %s (%s)", anchor, describeBound(*result), result.Reason)
		}
		if result.Reason == "" {
			t.Errorf("%q has no reason", anchor)
		}
	}

	// Scalar storage keeps its bound, so the rule narrows what a declaration may
	// hold rather than rejecting the form: an initializer the rules classify, an
	// inferred scalar, several names in one specification, and a declaration whose
	// value is the zero value all store fixed-width scalars.
	const supported = `package demo

func Scalar(xs []int) int {
	var count int = 0
	var total = count + 1
	var first, second int = 0, 1
	var missing int
	var copied = xs[0]
	_, _, _, _, _ = first, second, missing, copied, count
	return total
}
`
	classified, _ := analyzeSource(t, supported)
	for _, anchor := range []string{
		"var count int = 0", "var total = count + 1", "var first, second int = 0, 1",
		"var missing int", "var copied = xs[0]",
	} {
		result := findByAnchor(t, classified, supported, anchor)
		if result == nil {
			t.Errorf("no result for %q", anchor)
			continue
		}
		if !result.Supported() || result.Time.Certainty != analysis.CertaintyEstablished {
			t.Errorf("%q is %s: %s", anchor, describeBound(*result), result.Reason)
		}
	}
}

// TestLiteralValuesNeverAppearInReasons covers literals whose values are long or
// contain a newline, reached from declarations, statements, and expressions.
//
// Reasoning: a reason is evidence about a construct, and a literal's own contents
// are not evidence about it — the rules care which kind of literal it is, not
// what the value spells. Quoting the value would echo an arbitrarily long
// payload into every reason of every target that encloses it, and a raw string
// would additionally break the single-line shape a reason has. Naming the kind
// says everything the rule used to reach its conclusion.
//
// The deep call chain in the last function is covered for the same reason: a
// reason that copied a nested chain would grow with the chain's source.
func TestLiteralValuesNeverAppearInReasons(t *testing.T) {
	payload := strings.Repeat("s", 600)
	src := "package demo\n\n" +
		"func quoted() string {\n\treturn \"" + payload + "\"\n}\n\n" +
		"func raw() string {\n\treturn `" + "\nMARKER\n" + payload + "`\n}\n\n" +
		"func concatenated() string {\n\treturn `" + payload + "` + `" + "\nMARKER\n" + payload + "`\n}\n\n" +
		"func bound() {\n\traw := `" + payload + "`\n\t_ = len(raw)\n}\n\n" +
		"func deep() int {\n\treturn f()()()()()()()()()()\n}\n"

	report, _ := analyzeSource(t, src)
	// The three scopes a reason can be about are all present, so the check below
	// covers a function, a statement, and an expression.
	kinds := map[analysis.TargetKind]bool{}
	for _, result := range report.Results {
		kinds[result.Kind] = true
	}
	for _, kind := range []analysis.TargetKind{analysis.TargetFunction, analysis.TargetStatement,
		analysis.TargetExpression} {
		if !kinds[kind] {
			t.Errorf("the fixture produced no %v result", kind)
		}
	}

	for _, result := range report.Results {
		if len(result.Reason) > 512 {
			t.Errorf("%v %s has a %d-byte reason: %s",
				result.Kind, result.Name, len(result.Reason), result.Reason)
		}
		if strings.Contains(result.Reason, payload) {
			t.Errorf("%v %s echoes the literal's value: %s", result.Kind, result.Name, result.Reason)
		}
		if strings.Contains(result.Reason, "MARKER") {
			t.Errorf("%v %s echoes marker-like text: %s", result.Kind, result.Name, result.Reason)
		}
		if strings.ContainsAny(result.Reason, "\n\r") {
			t.Errorf("%v %s reason is not a single line: %q", result.Kind, result.Name, result.Reason)
		}
	}

	// The reason still says what it is about: the literal is named by kind, and a
	// deeply nested call is named as a chain of calls rather than copied level by
	// level.
	for _, expected := range []struct{ anchor, text string }{
		{"func quoted", "string literal"},
		{"func raw", "string literal"},
		{"func deep", "the call to"},
		{"func deep", "nested chain"},
	} {
		result := findByAnchor(t, report, src, expected.anchor)
		if result == nil {
			t.Errorf("no result for %q", expected.anchor)
			continue
		}
		if !strings.Contains(result.Reason, expected.text) {
			t.Errorf("%q reason does not name %q: %s", expected.anchor, expected.text, result.Reason)
		}
	}
}

// reasonTotals measures how much explanation a fixture of a given width costs.
type reasonTotals struct {
	report      analysis.Report
	source      string
	results     int
	longest     int
	longestText string
	total       int
}

// measureReasons analyzes a return of one opaque call plus that many scalar
// terms, and totals the reasons the report carries.
func measureReasons(t *testing.T, terms int) reasonTotals {
	t.Helper()
	var body strings.Builder
	body.WriteString("package demo\n\nfunc g() int { value := 1; return value }\n\nfunc Big() int {\n\treturn g()")
	for range terms {
		body.WriteString(" + 1")
	}
	body.WriteString("\n}\n")
	report, _ := analyzeSource(t, body.String())

	totals := reasonTotals{report: report, source: body.String(), results: len(report.Results)}
	for _, result := range report.Results {
		if len(result.Reason) > totals.longest {
			totals.longest, totals.longestText = len(result.Reason), result.Reason
		}
		totals.total += len(result.Reason)
	}
	return totals
}

func TestLocalVariableGroups(t *testing.T) {
	for _, tc := range []struct {
		name, decls, body, want string
		assumptions             int
		zero, explicit          bool
	}{
		{"one zero", "var x int", "return x", establishedBound, 0, true, false},
		{"zero group", "var (x,y int; z int)", "return x+y+z", establishedBound, 0, true, false},
		{"explicit group", "var (x,y=1,2;z=x+y)", "return z", establishedBound, 0, false, true},
		{"both", "var (x int;y=x+1)", "return y", establishedBound, 0, true, true},
		{"assumptions", "var (x=len(xs);y int;z=cap(xs))", "return x+y+z", conditionalBound, 2, true, true},
		{"callback", "var (x int; y=f(); z int)", "return x+y+z", boundUnknown, 0, false, false},
		{"aggregate", "var (x int;y [8]int)", "return x+y[0]", boundUnknown, 0, false, false},
		{"multi-value call", "var (x,y=pair();z int)", "return x+y+z", boundUnknown, 0, false, false},
		{"empty", "var ()", "return 0", boundUnknown, 0, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl("var pair func()(int,int)", "func Total(xs []int,f func()int)int{"+tc.decls+";"+tc.body+"}")
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v", report.TypeErrors)
			}
			statement := resultAt(t, report, src, tc.decls)
			for _, r := range []analysis.Result{statement, declarationOf(t, report, "Total")} {
				if describeBound(r) != tc.want || len(r.Time.Assumptions) != tc.assumptions {
					t.Errorf("%s = %s assuming %v, want %s with %d assumptions", r.Kind, describeBound(r), r.Time.Assumptions, tc.want, tc.assumptions)
				}
			}
			text := strings.Join(statement.Time.Evidence, " ")
			if strings.Contains(text, "zero") != tc.zero || strings.Contains(text, "initializer") != tc.explicit {
				t.Errorf("wrong initialization evidence: %q", text)
			}
		})
	}
}
