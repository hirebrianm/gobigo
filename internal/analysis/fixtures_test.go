package analysis_test

import (
	"go/ast"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// The expectations below are reasoned by hand from the cost model documented on
// the analysis package, not generated from the analyzer's output. Each fixture
// pairs a construct with the outcome the rules must produce, and the negative
// fixtures are as important as the positive ones: a rule that silently widened
// would still pass the positive cases.

const (
	// establishedBound and conditionalBound are how describeBound renders the
	// two supported constant bounds, and linearBound the one supported growing
	// bound, so an expectation states the whole claim rather than only its kind.
	establishedBound = "Θ(1)/established"
	conditionalBound = "Θ(1)/conditional"
	linearBound      = "Θ(1 + n)/established"
	boundUnknown     = "unknown"
)

// TestArithmeticOnIntParameters covers the positive core: fixed-width scalar
// arithmetic on explicit int parameters, with an assignment and a return.
//
// Reasoning: a and b are int parameters, so reading each is one load; a + b is
// one integer add; storing the sum is one fixed-width store; returning it copies
// one fixed-width value. Nothing in the body depends on an input size, so the
// inclusive cost of one invocation is a constant, and no precondition is outside
// this file — which is what makes it established rather than conditional.
func TestArithmeticOnIntParameters(t *testing.T) {
	const src = `package demo

func Add(a, b int) int {
	sum := a + b
	return sum
}
`
	report, _ := analyzeSource(t, src)
	checkResults(t, report, src, []want{
		{kind: analysis.TargetFunction, name: "Add", anchor: "func Add",
			bound: establishedBound, certainty: analysis.CertaintyEstablished,
			reason: "supported constant-time operations"},
		{kind: analysis.TargetStatement, anchor: "sum := a + b",
			bound: establishedBound, certainty: analysis.CertaintyEstablished,
			reason: "short declaration"},
		{kind: analysis.TargetExpression, anchor: "a + b",
			bound: establishedBound, certainty: analysis.CertaintyEstablished,
			reason: "arithmetic"},
		{kind: analysis.TargetStatement, anchor: "return sum",
			bound: establishedBound, certainty: analysis.CertaintyEstablished,
			reason: "return"},
	})
}

// TestSliceLengthAndIndexing covers len of a slice and scalar indexing.
//
// Reasoning: len(xs) reads the length from the slice descriptor, which is one
// load rather than a traversal, so it is Θ(1). xs[0] bounds-checks and computes
// an address, both constant, and neither depends on the slice's length. The
// arithmetic over the two is constant.
//
// The len claim is conditional, not established: the checker resolved len to the
// predeclared built-in using this file alone, and any other file in the package
// could declare len. That is exactly the unverifiable precondition the package
// documents, so the result carries it as an assumption instead of asserting
// certainty it does not have.
func TestSliceLengthAndIndexing(t *testing.T) {
	const src = `package demo

func First(xs []int) int {
	n := len(xs)
	return xs[0] + n
}
`
	report, _ := analyzeSource(t, src)
	checkResults(t, report, src, []want{
		{kind: analysis.TargetFunction, name: "First", anchor: "func First",
			bound: conditionalBound, certainty: analysis.CertaintyConditional, assumptions: 1,
			reason: "supported constant-time operations"},
		{kind: analysis.TargetStatement, anchor: "n := len(xs)",
			bound: conditionalBound, certainty: analysis.CertaintyConditional, assumptions: 1,
			reason: "short declaration"},
		{kind: analysis.TargetExpression, anchor: "len(xs)",
			bound: conditionalBound, certainty: analysis.CertaintyConditional, assumptions: 1,
			reason: "len of a slice"},
		{kind: analysis.TargetStatement, anchor: "return xs[0] + n",
			bound: establishedBound, certainty: analysis.CertaintyEstablished,
			reason: "return"},
		{kind: analysis.TargetExpression, anchor: "xs[0] + n",
			bound: establishedBound, certainty: analysis.CertaintyEstablished,
			reason: "arithmetic"},
	})

	// The indexing itself is supported on its own, which the enclosing arithmetic
	// does not hide: reading xs[0] is constant even though the declaration above
	// it is conditional.
	indexing := findResult(t, report, src, analysis.TargetExpression, "xs[0] + n")
	if indexing == nil {
		t.Fatal("the arithmetic expression has no result")
	}
}

// TestOpaqueCallNestedInArithmetic covers a known part surviving inside an
// unknown whole.
//
// Reasoning: External has no body, so its cost is not established by this file.
// The enclosing addition therefore cannot be constant, and neither can the
// statement or the function. But len(xs) inside that addition is independently
// supported, and its own result must stay visible rather than disappearing with
// the expression that contains it.
func TestOpaqueCallNestedInArithmetic(t *testing.T) {
	const src = `package demo

func External(n int) int

func Mix(a int, xs []int) int {
	return a + len(xs) + External(a)
}
`
	report, _ := analyzeSource(t, src)
	checkResults(t, report, src, []want{
		{kind: analysis.TargetFunction, name: "External", anchor: "func External",
			bound: boundUnknown, reason: "without a body"},
		{kind: analysis.TargetFunction, name: "Mix", anchor: "func Mix",
			bound: boundUnknown, reason: "not a supported constant-time function"},
		{kind: analysis.TargetStatement, anchor: "return a + len(xs) + External(a)",
			bound: boundUnknown, reason: "External"},
		{kind: analysis.TargetExpression, anchor: "a + len(xs) + External(a)",
			bound: boundUnknown, reason: "External"},
		{kind: analysis.TargetExpression, anchor: "a + len(xs)",
			bound: conditionalBound, certainty: analysis.CertaintyConditional, assumptions: 1,
			reason: "arithmetic"},
		{kind: analysis.TargetExpression, anchor: "len(xs)",
			bound: conditionalBound, certainty: analysis.CertaintyConditional, assumptions: 1,
			reason: "len of a slice"},
		{kind: analysis.TargetExpression, anchor: "External(a)",
			bound: boundUnknown, reason: "its callee"},
	})
}

// TestShadowedLen covers the case discovery cannot see and the checker can.
//
// Reasoning: syntax.Discover parses with SkipObjectResolution, so len in the tree
// says nothing about what it denotes. Here len is declared as a local variable
// holding a function, so the call is an ordinary call to that function and its
// cost is whatever the function costs. Classifying it as the built-in len would
// be unsound, and the result must say the name is shadowed rather than reporting
// a bound.
func TestShadowedLen(t *testing.T) {
	const src = `package demo

func Shadowed(xs []int) int {
	len := func([]int) int { return 0 }
	return len(xs)
}
`
	report, _ := analyzeSource(t, src)
	checkResults(t, report, src, []want{
		{kind: analysis.TargetFunction, name: "Shadowed", anchor: "func Shadowed",
			bound: boundUnknown, reason: "not a supported constant-time function"},
		{kind: analysis.TargetStatement, anchor: "len := func([]int) int { return 0 }",
			bound: boundUnknown, reason: "not fixed-width"},
		{kind: analysis.TargetClosure, anchor: "func([]int) int { return 0 }",
			bound: establishedBound, certainty: analysis.CertaintyEstablished,
			reason: "supported constant-time operations"},
		{kind: analysis.TargetStatement, anchor: "return 0 }",
			bound: establishedBound, certainty: analysis.CertaintyEstablished,
			reason: "return"},
		{kind: analysis.TargetStatement, anchor: "return len(xs)",
			bound: boundUnknown, reason: "shadowed"},
		{kind: analysis.TargetExpression, anchor: "len(xs)",
			bound: boundUnknown, reason: "shadowed"},
	})
}

// Comparing two variable strings may scan their contents, so it carries no
// fixed bound here. A bare join of two string parameters is a different matter:
// both inputs occur, the source fixes the joins, and the full-materialization
// assumption charges the result even when an input is empty, so the declaration
// and its return take conditional Θ(1 + n + m) over the two byte lengths in
// parameter order. The + tree itself carries no bound of the rule's own and
// keeps the ordinary unknown outcome.
func TestStringWorkIsConservative(t *testing.T) {
	const src = `package demo

func Cmp(s, t string) bool {
	return s == t
}

func Join(s, t string) string {
	return s + t
}
`
	report, _ := analyzeSource(t, src)
	checkResults(t, report, src, []want{
		{kind: analysis.TargetFunction, name: "Cmp", anchor: "func Cmp",
			bound: boundUnknown, reason: "not a supported constant-time function"},
		{kind: analysis.TargetStatement, anchor: "return s == t",
			bound: boundUnknown, reason: "s is not a resolved fixed-width scalar"},
		{kind: analysis.TargetExpression, anchor: "s == t",
			bound: boundUnknown, reason: "s is not a resolved fixed-width scalar"},
		{kind: analysis.TargetFunction, name: "Join", anchor: "func Join",
			bound: "Θ(1 + n + m)/conditional", certainty: analysis.CertaintyConditional,
			assumptions: 3, reason: "joins both string parameters"},
		{kind: analysis.TargetStatement, anchor: "return s + t",
			bound: "Θ(1 + n + m)/conditional", certainty: analysis.CertaintyConditional,
			assumptions: 3, reason: "hands back the concatenation"},
		{kind: analysis.TargetExpression, anchor: "s + t",
			bound: boundUnknown, reason: "s is not a resolved fixed-width scalar"},
	})
}

// TestShortDeclarationCopyingAnAggregate covers a slice assignment.
//
// Reasoning: assigning a slice copies its descriptor and, for a literal, builds
// the elements. No rule supports that assignment, so it and the declaration
// holding it stay unknown: nothing proves them constant, and the unknown is not a
// claim that they cost more. The result must not fall back to constant just
// because a slice is often described as a cheap header. The return is a separate
// claim: handing one existing variable to an identical descriptor result copies
// one fixed-size value, which is the variable return rule's own Θ(1) and the same
// claim the whole-body direct return rule already makes for `return xs`.
func TestShortDeclarationCopyingAnAggregate(t *testing.T) {
	const src = `package demo

func Copy(xs []int) []int {
	ys := xs
	return ys
}
`
	report, _ := analyzeSource(t, src)
	checkResults(t, report, src, []want{
		{kind: analysis.TargetFunction, name: "Copy", anchor: "func Copy",
			bound: boundUnknown, reason: "not a supported constant-time function"},
		{kind: analysis.TargetStatement, anchor: "ys := xs",
			bound: boundUnknown, reason: "not fixed-width"},
		{kind: analysis.TargetStatement, anchor: "return ys",
			bound: establishedBound, certainty: analysis.CertaintyEstablished,
			reason: "return of an existing variable copies one fixed-size value"},
	})
}

// TestGenericsStayConservative covers a generic function and a type constraint.
//
// Reasoning: the cost of a generic function depends on the type arguments, which
// this analysis does not see, so the declaration is unknown. Inside the body the
// operands have the type parameter's type, which is not a resolved fixed-width
// scalar, so those operations are unknown too.
//
// The union in the constraint is a binary expression in the syntax tree, but it
// is type syntax: nothing evaluates it. Recording it as an operation would report
// work the program never performs, so it must not appear.
func TestGenericsStayConservative(t *testing.T) {
	const src = `package demo

func Max[T int | float64](a, b T) T {
	if a > b {
		return a
	}
	return b
}
`
	report, _ := analyzeSource(t, src)
	checkResults(t, report, src, []want{
		{kind: analysis.TargetFunction, name: "Max", anchor: "func Max",
			bound: boundUnknown, reason: "generic"},
		{kind: analysis.TargetStatement, anchor: "if a > b {",
			bound: boundUnknown, reason: "GoBigO combines branch costs"},
		{kind: analysis.TargetExpression, anchor: "a > b",
			bound: boundUnknown, reason: "not a resolved fixed-width scalar"},
		{kind: analysis.TargetStatement, anchor: "return a",
			bound: boundUnknown, reason: "not a resolved fixed-width scalar"},
		{kind: analysis.TargetStatement, anchor: "return b",
			bound: boundUnknown, reason: "not a resolved fixed-width scalar"},
	})
	if result := findResult(t, report, src, analysis.TargetExpression, "int | float64"); result != nil {
		t.Errorf("the type constraint was recorded as an operation: %s", result.Reason)
	}
}

// TestLoopWithConstantCostBody covers a loop whose body is supported.
//
// Reasoning: the loop's body is constant per entry, its ranged expression is the
// enclosing function's own slice parameter, and every statement of the body
// completes, so both of its facts are established: an exact body count of one per
// element, and an inclusive Θ(1 + n) per entry into it. The enclosing declaration
// holds nothing but that loop and a declaration and a return around it, so it lifts
// the same bound. The statements inside the body stay constant per execution, and
// that question is independent of how many times the loop runs, so they keep their
// own results and no count.
func TestLoopWithConstantCostBody(t *testing.T) {
	const src = `package demo

func Total(xs []int) int {
	count := 0
	for _, x := range xs {
		count += x
	}
	return count
}
`
	report, _ := analyzeSource(t, src)
	checkResults(t, report, src, []want{
		{kind: analysis.TargetFunction, name: "Total", anchor: "func Total",
			bound: linearBound, certainty: analysis.CertaintyEstablished,
			reason: "per invocation is Θ(1 + n) where n = len(xs)"},
		{kind: analysis.TargetStatement, anchor: "count := 0",
			bound: establishedBound, certainty: analysis.CertaintyEstablished,
			reason: "short declaration"},
		{kind: analysis.TargetStatement, anchor: "for _, x := range xs {",
			bound: linearBound, certainty: analysis.CertaintyEstablished,
			reason: "per entry into this loop is Θ(1 + n)"},
		{kind: analysis.TargetStatement, anchor: "count += x",
			bound: establishedBound, certainty: analysis.CertaintyEstablished,
			reason: "assignment"},
		{kind: analysis.TargetStatement, anchor: "return count",
			bound: establishedBound, certainty: analysis.CertaintyEstablished,
			reason: "return"},
	})
	// The count belongs to the range statement alone: it is reported under the
	// statement kind the loop is, it says what it counts against, and no other
	// result in the file carries one.
	loops := 0
	for _, result := range report.Results {
		_, isRange := result.Target.Node.(*ast.RangeStmt)
		if result.Trips == nil {
			if isRange {
				t.Errorf("the recognized loop at line %d carries no count", result.Target.Range.Start.Line)
			}
			continue
		}
		if !isRange {
			t.Errorf("the %s at line %d carries a count", result.Kind, result.Target.Range.Start.Line)
			continue
		}
		loops++
		if result.Kind != analysis.TargetStatement {
			t.Errorf("the loop is reported as %v, want statement", result.Kind)
		}
		if result.Trips.Scope != "per entry into this loop" ||
			result.Trips.Dimension.Name != "xs" ||
			result.Trips.Dimension.Definition != "n = len(xs)" ||
			result.Trips.Certainty != analysis.CertaintyEstablished {
			t.Errorf("count = %+v", *result.Trips)
		}
		if len(result.Trips.Evidence) == 0 {
			t.Errorf("the count carries no evidence")
		}
	}
	if loops != 1 {
		t.Errorf("%d counts reported, want 1", loops)
	}
}

// TestClosuresAreClassifiedSeparately covers a closure and its enclosing
// function.
//
// Reasoning: declaring a closure does not run its body, so the closure gets its
// own result for one invocation of the literal and the enclosing statement is
// judged on the declaration itself — which stores a function value and is not a
// fixed-width scalar. The enclosing function is therefore unknown because of the
// declaration, not because a closure body was summed into it or ignored.
func TestClosuresAreClassifiedSeparately(t *testing.T) {
	const src = `package demo

func Make() int {
	f := func() int { return 7 }
	_ = f
	return 0
}
`
	report, _ := analyzeSource(t, src)
	checkResults(t, report, src, []want{
		{kind: analysis.TargetFunction, name: "Make", anchor: "func Make",
			bound: boundUnknown, reason: "not a supported constant-time function"},
		{kind: analysis.TargetStatement, anchor: "f := func() int { return 7 }",
			bound: boundUnknown, reason: "not fixed-width"},
		{kind: analysis.TargetClosure, anchor: "func() int { return 7 }",
			bound: establishedBound, certainty: analysis.CertaintyEstablished,
			reason: "supported constant-time operations"},
		{kind: analysis.TargetStatement, anchor: "return 7 }",
			bound: establishedBound, certainty: analysis.CertaintyEstablished,
			reason: "return"},
		{kind: analysis.TargetStatement, anchor: "_ = f",
			bound: boundUnknown, reason: "not a resolved fixed-width scalar"},
		{kind: analysis.TargetStatement, anchor: "return 0",
			bound: establishedBound, certainty: analysis.CertaintyEstablished,
			reason: "return"},
	})
}

// TestMethodWithReceiver covers a method on a pointer receiver.
//
// Reasoning: c.n++ reads and writes one fixed-width field, and returning c.n
// copies one fixed-width value, so one invocation is constant. The receiver is a
// pointer, and nothing about the method depends on an input size.
func TestMethodWithReceiver(t *testing.T) {
	const src = `package demo

type Counter struct{ n int }

func (c *Counter) Bump() int {
	c.n++
	return c.n
}
`
	report, _ := analyzeSource(t, src)
	checkResults(t, report, src, []want{
		{kind: analysis.TargetStatement, anchor: "type Counter",
			bound: boundUnknown, reason: "introduces a type"},
		{kind: analysis.TargetFunction, name: "Bump", anchor: "func (c *Counter) Bump",
			bound: establishedBound, certainty: analysis.CertaintyEstablished,
			reason: "supported constant-time operations"},
		{kind: analysis.TargetStatement, anchor: "c.n++",
			bound: establishedBound, certainty: analysis.CertaintyEstablished,
			reason: "fixed-width scalar"},
		{kind: analysis.TargetStatement, anchor: "return c.n",
			bound: establishedBound, certainty: analysis.CertaintyEstablished,
			reason: "return"},
	})
}

// TestBodylessDeclarationIsUnknown covers a declaration with no body.
//
// Reasoning: there is no body to account for. An external, assembly, or linker-
// supplied implementation may cost anything, so the only honest result is
// unknown.
func TestBodylessDeclarationIsUnknown(t *testing.T) {
	const src = `package demo

func Declared()
`
	report, _ := analyzeSource(t, src)
	checkResults(t, report, src, []want{
		{kind: analysis.TargetFunction, name: "Declared", anchor: "func Declared",
			bound: boundUnknown, reason: "without a body"},
	})
}

// TestUnresolvedImportDoesNotEraseOtherStatements covers a standalone file whose
// import cannot be resolved.
//
// Reasoning: the import cannot be resolved, so nope.Value has no established
// type and the expression that uses it is unknown. But that gap is local: the
// declaration and addition on the line above depend on nothing unresolved, so
// they keep their supported results. An unresolved import limits what depends on
// it; it does not condemn the file.
func TestUnresolvedImportDoesNotEraseOtherStatements(t *testing.T) {
	const src = `package demo

import "github.com/example/nope/nope"

func Use(a int) int {
	sum := a + 1
	return sum + nope.Value
}
`
	report, _ := analyzeSource(t, src)
	checkResults(t, report, src, []want{
		{kind: analysis.TargetStatement, anchor: "import ",
			bound: boundUnknown, reason: "import declaration"},
		{kind: analysis.TargetFunction, name: "Use", anchor: "func Use",
			bound: boundUnknown, reason: "not a supported constant-time function"},
		{kind: analysis.TargetStatement, anchor: "sum := a + 1",
			bound: establishedBound, certainty: analysis.CertaintyEstablished,
			reason: "short declaration"},
		{kind: analysis.TargetExpression, anchor: "a + 1",
			bound: establishedBound, certainty: analysis.CertaintyEstablished,
			reason: "arithmetic"},
		{kind: analysis.TargetStatement, anchor: "return sum + nope.Value",
			bound: boundUnknown, reason: "not resolved"},
		{kind: analysis.TargetExpression, anchor: "sum + nope.Value",
			bound: boundUnknown, reason: "not resolved"},
	})

	// The import is outside this isolated analysis, which is a limitation and not
	// a claim that the file is ill typed: nothing here is invalid Go, the checker
	// simply cannot see the imported package.
	if report.IllTyped {
		t.Error("an unresolved import was reported as the file being ill typed")
	}
	if len(report.TypeErrors) != 0 {
		t.Errorf("an unresolved import was reported as a type error: %v", report.TypeErrors)
	}
	if !hasLimitation(report, "imports were not loaded") {
		t.Errorf("the report does not list the unresolved import: %v", report.Limitations)
	}
}

// TestStandardImportStaysOutsideTheAnalysis covers an import of a standard
// package, which this analysis does not load either.
//
// Reasoning: no importer is installed, so nothing is read from a build list, an
// import cache, or a network — not even for "fmt" and "strings", which any
// machine with a Go toolchain could resolve. The import is a limitation, the
// calls that go through it are unknown because a call's cost belongs to its
// callee anyway, and the scalar arithmetic in the same file keeps its result. The
// file is not called ill typed for missing context.
func TestStandardImportStaysOutsideTheAnalysis(t *testing.T) {
	const src = `package demo

import (
	"fmt"
	"strings"
)

func Use(a int) int {
	fmt.Println(a)
	total := a + 1
	_ = strings.ToUpper("x")
	return total
}
`
	report, _ := analyzeSource(t, src)
	if !hasLimitation(report, "imports were not loaded") {
		t.Errorf("the report does not list the imports: %v", report.Limitations)
	}
	for _, path := range []string{"fmt", "strings"} {
		if !strings.Contains(strings.Join(report.Limitations, "\n"), path) {
			t.Errorf("the limitation does not name %s: %v", path, report.Limitations)
		}
	}
	if report.IllTyped {
		t.Error("a file that imports a package this analysis cannot load is not ill typed")
	}
	if len(report.TypeErrors) != 0 {
		t.Errorf("an unloaded import was reported as a type error: %v", report.TypeErrors)
	}
	declaration := findResult(t, report, src, analysis.TargetStatement, "total := a + 1")
	if declaration == nil || !declaration.Supported() {
		t.Errorf("the independent arithmetic lost its result: %v", declaration)
	}
}

// TestIllTypedProgramFailsClosed covers a syntax-valid program that does not
// type-check.
//
// Reasoning: the file parses, and every operation in Bad looks like supported
// scalar work, but redeclaring sum with := is a type error, so the checker
// reported a problem at that position. Bad and the statement holding that
// position have no established cost and must not be classified confidently, while
// Good — a sibling whose range does not hold the problem — and the statements
// beside the problem keep their results. The problem is reported with its
// position, as this analyzer's own statement of consequence rather than the
// checker's prose.
func TestIllTypedProgramFailsClosed(t *testing.T) {
	const src = `package demo

func Good(a int) int {
	return a + 1
}

func Bad(a int) int {
	sum := a * 2
	sum := sum + 1
	return sum
}
`
	report, _ := analyzeSource(t, src)
	good := findResult(t, report, src, analysis.TargetFunction, "func Good")
	if good == nil {
		t.Fatal("the sibling function has no result")
	}
	if !good.Supported() || good.Time.Certainty != analysis.CertaintyEstablished {
		t.Errorf("the sibling function lost its result: %s (%s)", describeBound(*good), good.Reason)
	}
	// Containment is by physical path: the nodes whose range holds the problem's
	// position fail closed, and everything outside it keeps its result.
	for _, anchor := range []string{"func Bad", "sum := sum + 1"} {
		result := findByAnchor(t, report, src, anchor)
		if result == nil {
			t.Errorf("no result for %q", anchor)
			continue
		}
		if result.Time.Supported() {
			t.Errorf("%q is supported: %s (%s)", anchor, describeBound(*result), result.Reason)
		}
		if !strings.Contains(result.Reason, "type checker reported a problem") {
			t.Errorf("%q does not fail closed: %s", anchor, result.Reason)
		}
	}
	for _, anchor := range []string{"sum := a * 2", "return sum", "a * 2", "sum + 1"} {
		result := findByAnchor(t, report, src, anchor)
		if result == nil {
			t.Errorf("no result for %q", anchor)
			continue
		}
		if !result.Supported() {
			t.Errorf("%q lost its result: %s", anchor, result.Reason)
		}
	}
	if !report.IllTyped {
		t.Error("the report does not mark the file ill typed")
	}
	if len(report.TypeErrors) != 1 {
		t.Fatalf("got %d type errors, want 1: %v", len(report.TypeErrors), report.TypeErrors)
	}
	if !hasPosition(report.TypeErrors[0], "line 9") {
		t.Errorf("the type error does not name its line: %q", report.TypeErrors[0])
	}
	if !hasLimitation(report, "type checker reported problems") {
		t.Errorf("the report does not state the ill-typed limitation: %v", report.Limitations)
	}
}

// TestUnsupportedConstructsStayConservative covers the constructs the package
// deliberately leaves alone.
//
// Reasoning: each of these has a cost this analysis cannot establish from the
// file. The branch has no independent bound and a map operation's cost
// is not guaranteed by the language, an interface comparison may dispatch
// dynamically, a channel operation waits for a peer, defer and go change when
// work happens. None may default to constant.
func TestUnsupportedConstructsStayConservative(t *testing.T) {
	const src = `package demo

func Shapes(xs []int, m map[int]int, c chan int, a, b any) int {
	if len(xs) > 0 {
		_ = m[0]
	}
	_ = <-c
	_ = a == b
	defer func() {}()
	go func() {}()
	return 0
}
`
	report, _ := analyzeSource(t, src)
	for _, result := range report.Results {
		if result.Kind != analysis.TargetFunction || result.Name != "Shapes" {
			continue
		}
		if result.Time.Supported() {
			t.Errorf("Shapes is supported: %s", describeBound(result))
		}
	}
	// The function as a whole must be unknown, and so must the branch, the
	// channel receive, and the interface comparison.
	unknownAnchors := []string{"if len(xs) > 0 {", "_ = <-c", "_ = a == b", "_ = m[0]", "defer func() {}()", "go func() {}()"}
	for _, anchor := range unknownAnchors {
		result := findResult(t, report, src, analysis.TargetStatement, anchor)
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
}

// TestParenthesizedAndPointerOperands covers len over a parenthesized slice and
// over a dereferenced pointer.
//
// Reasoning: parentheses do not change what an expression denotes, so len((xs))
// is the same descriptor load as len(xs). A pointer to a slice dereferences to
// the slice, and reading the pointer is a load and len the resulting slice reads
// its length from the descriptor; both are constant. Neither shape is a complex
// operation the rules must refuse, so both stay supported and conditional on the
// predeclared built-in not being shadowed elsewhere in the package.
func TestParenthesizedAndPointerOperands(t *testing.T) {
	const src = `package demo

func Paren(xs []int) int {
	return len((xs))
}

func Deref(p *[]int) int {
	return len(*p)
}
`
	report, _ := analyzeSource(t, src)
	for _, anchor := range []string{"len((xs))", "len(*p)"} {
		result := findResult(t, report, src, analysis.TargetExpression, anchor)
		if result == nil {
			t.Errorf("no result for %q", anchor)
			continue
		}
		if !result.Supported() {
			t.Errorf("%q is not supported: %s (%s)", anchor, describeBound(*result), result.Reason)
			continue
		}
		if result.Time.Certainty != analysis.CertaintyConditional {
			t.Errorf("%q is %v, want conditional", anchor, result.Time.Certainty)
		}
		if len(result.Time.Assumptions) == 0 {
			t.Errorf("%q is conditional but lists no assumptions", anchor)
		}
		if result.Reason == "" {
			t.Errorf("%q has no reason", anchor)
		}
	}
}

// findByAnchor returns the first result whose target begins at the anchor, of any
// kind, or nil when the report holds none.
func findByAnchor(t *testing.T, report analysis.Report, src, anchor string) *analysis.Result {
	t.Helper()
	line, column := positionOf(t, src, anchor)
	for i := range report.Results {
		result := &report.Results[i]
		if result.Target.Range.Start.Line == line && result.Target.Range.Start.Column == column {
			return result
		}
	}
	return nil
}

// findResult returns the first result of a kind whose target begins at the
// anchor, or nil when the report holds none.
func findResult(t *testing.T, report analysis.Report, src string, kind analysis.TargetKind, anchor string) *analysis.Result {
	result := findByAnchor(t, report, src, anchor)
	if result == nil || result.Kind != kind {
		return nil
	}
	return result
}

// hasLimitation reports whether the report states a limitation containing text.
func hasLimitation(report analysis.Report, text string) bool {
	for _, limitation := range report.Limitations {
		if strings.Contains(limitation, text) {
			return true
		}
	}
	return false
}

// hasPosition reports whether a rendered problem names a physical line.
func hasPosition(problem, text string) bool { return strings.Contains(problem, text) }
