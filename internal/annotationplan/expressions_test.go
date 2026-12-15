package annotationplan_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/annotationplan"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
	"github.com/hirebrianm/gobigo/internal/workflow"
)

// These tests cover the two detail levels that carry expression detail. Every
// expectation is reasoned by hand from the cost model internal/analysis documents
// and from specification sections 2.5, 5.5, and 2.9: each fixture is chosen so the
// bound a construct must receive, and the source text an excerpt must carry, follows
// from the source rather than from what the implementation produced.

// reasonArith is the analysis explanation the supported arithmetic in the fixtures
// below carries. The unknown-call reason and the shadowing assumption are the ones
// plan_test.go already names.
const reasonArith = "arithmetic on two resolved fixed-width scalars of the same class"

// sumExpressions and sumEducational are addFixture after one published run at each of
// the two new levels, written out literally: the separated summary above the
// documented declaration, one block for the statement that holds a nested operation,
// and the compact line the plain return keeps at the expressions level.
const sumExpressions = "package demo\n" +
	"\n" +
	"// gobigo:begin\n" +
	"// gobigo| Function: Add\n" +
	"// gobigo| Time: Θ(1)\n" +
	"// gobigo| Additional space: Θ(1)\n" +
	"// gobigo| Output space: Θ(1)\n" +
	"// gobigo:end:sep\n" +
	"\n" +
	"// Add sums two counts.\n" +
	"func Add(a, b int) int {\n" +
	"\t// gobigo:begin\n" +
	"\t// gobigo| Time: Θ(1)\n" +
	"\t// gobigo| Subexpression: a + b\n" +
	"\t// gobigo+ inclusive time per execution: Θ(1)\n" +
	"\t// gobigo:end\n" +
	"\ttotal := a + b\n" +
	"\t// gobigo Time: Θ(1)\n" +
	"\treturn total\n" +
	"}\n"

// sumEducational adds the reasoning to each of them. An unsupported target would gain
// nothing: its explanation is already inside its Time value.
const sumEducational = "package demo\n" +
	"\n" +
	"// gobigo:begin\n" +
	"// gobigo| Function: Add\n" +
	"// gobigo| Time: Θ(1)\n" +
	"// gobigo| Additional space: Θ(1)\n" +
	"// gobigo| Output space: Θ(1)\n" +
	"// gobigo| Reason: every statement in the body is a supported constant-time operation\n" +
	"// gobigo:end:sep\n" +
	"\n" +
	"// Add sums two counts.\n" +
	"func Add(a, b int) int {\n" +
	"\t// gobigo:begin\n" +
	"\t// gobigo| Time: Θ(1)\n" +
	"\t// gobigo| Subexpression: a + b\n" +
	"\t// gobigo+ inclusive time per execution: Θ(1)\n" +
	"\t// gobigo+ supported by: " + reasonArith + "\n" +
	"\t// gobigo| Reason: every initializer is a supported fixed-width scalar operation\n" +
	"\t// gobigo:end\n" +
	"\ttotal := a + b\n" +
	"\t// gobigo:begin\n" +
	"\t// gobigo| Time: Θ(1)\n" +
	"\t// gobigo| Reason: every returned expression is a supported fixed-width scalar operation\n" +
	"\t// gobigo:end\n" +
	"\treturn total\n" +
	"}\n"

// TestExpressionsFoldEachResultIntoTheEnclosingStatement covers the representation of
// expression detail: one block per target, every expression result folded into it as
// its own group, and no comment of its own anywhere.
//
// Reasoning: the declaration is a straight-line body of supported scalar work, so it
// is an established constant and holds no expression of its own to fold. The short
// declaration holds one binary operation, which becomes one group whose value is the
// operation's own source and whose continuation states that operation's inclusive
// time per execution. The return holds only a plain reference, which the analysis
// reports no expression result for, so it keeps the compact line the statements level
// gives it.
func TestExpressionsFoldEachResultIntoTheEnclosingStatement(t *testing.T) {
	_, file := load(t, "sum.go", addFixture)
	result := plan(t, file, annotationplan.Expressions)

	checkRequests(t, result.Requests, []wantRequest{
		{line: 4, block: true, separator: true, fields: addSummaryFields},
		{line: 5, block: true, fields: [][2]string{
			{"Time", "Θ(1)"},
			{"Subexpression", "a + b"},
		}},
		{line: 6, fields: [][2]string{{"Time", "Θ(1)"}}},
	})
	if len(result.Omissions) != 0 {
		t.Errorf("the plan reported %d omissions, want none: %v", len(result.Omissions), result.Omissions)
	}

	// The group states the expression's inclusive time and nothing the analysis did
	// not report: no local, cumulative, iteration, or space figure appears anywhere.
	group := subexpressions(t, result.Requests[1])
	if len(group) != 1 {
		t.Fatalf("the statement holds %d groups, want one", len(group))
	}
	if group[0].Value != "a + b" {
		t.Errorf("the group's value is %q, want the expression's own source", group[0].Value)
	}
	if got := strings.Join(group[0].Continuations, "\n"); got != "inclusive time per execution: Θ(1)" {
		t.Errorf("the group's continuations are %q, want only its inclusive time", group[0].Continuations)
	}

	// No expression is requested on its own, and every expression result the report
	// holds is folded, so nothing is duplicated and nothing is lost.
	expressions := 0
	for _, r := range result.Report.Results {
		if r.Kind == analysis.TargetExpression {
			expressions++
		}
	}
	folded := 0
	for _, request := range result.Requests {
		switch request.Target.Node.(type) {
		case *ast.BinaryExpr, *ast.CallExpr:
			t.Errorf("line %d requested an annotation for the expression %T",
				request.Target.Range.Start.Line, request.Target.Node)
		}
		folded += len(subexpressions(t, request))
	}
	if expressions == 0 || folded != expressions {
		t.Errorf("the report holds %d expression results and the plan folded %d", expressions, folded)
	}
}

// TestShortStatementsStayCompactAtExpressions covers the quietest form the wider
// levels may use: a statement with no nested result keeps the compact line, and only
// a statement that carries expression detail becomes a block.
func TestShortStatementsStayCompactAtExpressions(t *testing.T) {
	// Every declared name is used, so the file is well typed: an unused name would
	// make the checker report a problem and every result in the body fail closed,
	// which would test the wrong thing.
	const src = "package demo\n" +
		"\n" +
		"// Count reports a fixed count beside a computed one.\n" +
		"func Count(a int) int {\n" +
		"\tfixed := 1\n" +
		"\treturn fixed + a\n" +
		"}\n"

	_, file := load(t, "compact.go", src)
	result := plan(t, file, annotationplan.Expressions)

	if len(result.Requests) != 3 {
		t.Fatalf("the plan holds %d requests, want three:\n%s",
			len(result.Requests), dumpRequests(t, result.Requests))
	}
	for _, want := range []struct {
		line  int
		block bool
	}{
		{line: 4, block: true},
		{line: 5, block: false},
		{line: 6, block: true},
	} {
		request := targetAt(t, result.Requests, want.line)
		if request.Annotation.Block != want.block {
			t.Errorf("line %d is a block = %v, want %v", want.line, request.Annotation.Block, want.block)
		}
	}
}

// TestNestedCallsAndBinaryOperatorsShareOneBlock covers the nesting case: a call
// whose argument is an arithmetic operation produces two expression results inside
// one statement, and both fold into that statement's single block, in discovery
// order, outermost first.
//
// Reasoning: the call is unresolved, so the statement is unknown, while its argument
// is supported scalar arithmetic and keeps its own established bound. Reporting only
// the unknown whole would erase the known part, which is what folding the argument's
// result alongside the call's prevents.
func TestNestedCallsAndBinaryOperatorsShareOneBlock(t *testing.T) {
	const src = "package demo\n" +
		"\n" +
		"import \"fmt\"\n" +
		"\n" +
		"// Report prints a count and returns it.\n" +
		"func Report(a int) int {\n" +
		"\tfmt.Println(a + 1)\n" +
		"\treturn a\n" +
		"}\n"

	_, file := load(t, "nested.go", src)
	result := plan(t, file, annotationplan.Expressions)

	statement := targetAt(t, result.Requests, 7)
	groups := subexpressions(t, statement)
	if len(groups) != 2 {
		t.Fatalf("the statement holds %d groups, want two:\n%s",
			len(groups), dumpRequests(t, result.Requests))
	}
	if groups[0].Value != "fmt.Println(a + 1)" || groups[1].Value != "a + 1" {
		t.Errorf("the groups are %q and %q, want the call and then its argument in discovery order",
			groups[0].Value, groups[1].Value)
	}
	if got := strings.Join(groups[0].Continuations, "\n"); got != "inclusive time per execution: unknown ("+reasonUnresolved+")" {
		t.Errorf("the call's continuation is %q, want its unknown bound", got)
	}
	if got := strings.Join(groups[1].Continuations, "\n"); got != "inclusive time per execution: Θ(1)" {
		t.Errorf("the argument's continuation is %q, want its established bound", got)
	}
	// One unit for the target: the statement holds one block, not one per result.
	if count := strings.Count(strings.Join(render(t, statement), "\n"), "// gobigo:begin"); count != 1 {
		t.Errorf("the statement's annotation holds %d begin markers, want one", count)
	}
}

// TestDuplicateTextKeepsItsOwnTarget covers two identical expressions in two
// different statements: each group carries the same source text, but each stays in
// the block of the statement it came from, so no detail crosses between them.
func TestDuplicateTextKeepsItsOwnTarget(t *testing.T) {
	const src = "package demo\n" +
		"\n" +
		"// Combine adds two counts and reports their sum.\n" +
		"func Combine(a, b int) int {\n" +
		"\tfirst := a + b\n" +
		"\tsecond := a + b\n" +
		"\treturn first + second\n" +
		"}\n"

	_, file := load(t, "duplicate.go", src)
	result := plan(t, file, annotationplan.Expressions)

	for _, line := range []int{5, 6, 7} {
		if groups := subexpressions(t, targetAt(t, result.Requests, line)); len(groups) != 1 {
			t.Fatalf("line %d holds %d groups, want one", line, len(groups))
		}
	}
	first := subexpressions(t, targetAt(t, result.Requests, 5))[0]
	second := subexpressions(t, targetAt(t, result.Requests, 6))[0]
	returned := subexpressions(t, targetAt(t, result.Requests, 7))[0]
	if first.Value != "a + b" || second.Value != "a + b" {
		t.Errorf("the two statements' groups carry %q and %q, want the same source text",
			first.Value, second.Value)
	}
	if returned.Value != "first + second" {
		t.Errorf("the return's group carries %q, want its own expression and not one from another statement",
			returned.Value)
	}
}

// TestExpressionsInsideAClosureStayInsideIt covers the closure boundary: an
// expression a function literal holds folds into a statement of that literal, and
// never bubbles out to the statement or the declaration enclosing the literal.
//
// Reasoning: the closure's body is a return of supported scalar arithmetic, so the
// group belongs to that return. The declaration statement that binds the closure is a
// separate target and carries no group, because the closure's work is not part of
// binding it.
func TestExpressionsInsideAClosureStayInsideIt(t *testing.T) {
	const src = "package demo\n" +
		"\n" +
		"// Twice applies a doubling function to a count.\n" +
		"func Twice(a int) int {\n" +
		"\tdouble := func(x int) int { return x + a }\n" +
		"\treturn double(a)\n" +
		"}\n"

	_, file := load(t, "closure.go", src)
	result := plan(t, file, annotationplan.Expressions)

	// The declaration on line 5 and the closure's own return share a physical line
	// but are distinct targets, and only the return carries the group.
	var closureReturn int
	for _, request := range result.Requests {
		if request.Target.Range.Start.Line != 5 {
			continue
		}
		groups := subexpressions(t, request)
		if _, isReturn := request.Target.Node.(*ast.ReturnStmt); isReturn {
			closureReturn++
			if len(groups) != 1 || groups[0].Value != "x + a" {
				t.Errorf("the closure's return holds %d groups, want the one expression it holds", len(groups))
			}
			continue
		}
		if len(groups) != 0 {
			t.Errorf("the declaration statement carries %d groups bubbled out of the closure", len(groups))
		}
	}
	if closureReturn != 1 {
		t.Errorf("the fixture produced %d closure returns, want one", closureReturn)
	}
	if groups := subexpressions(t, result.Requests[0]); len(groups) != 0 {
		t.Error("the enclosing declaration carries a group from inside the closure")
	}
	if len(result.Omissions) != 0 {
		t.Errorf("the plan reported %d omissions, want none: %v", len(result.Omissions), result.Omissions)
	}
}

// TestConditionalGroupsKeepTheirCertainty covers how a conditional expression result
// is carried: the group states the conditional tag, and it states the assumptions its
// own bound depends on unless the enclosing block already states them.
//
// Reasoning: len of a slice is conditional, because this analysis cannot read a
// sibling file that might shadow len. An enclosing operation lists every assumption
// it is composed of, so a statement that is itself conditional states them once in
// its Assumptions field and its groups carry the tag alone. A statement whose own
// bound is unknown states no assumption, so its conditional group must carry the
// assumption itself rather than leave it unsaid.
func TestConditionalGroupsKeepTheirCertainty(t *testing.T) {
	const conditional = "package demo\n" +
		"\n" +
		"// Count reports the length of xs.\n" +
		"func Count(xs []int) int {\n" +
		"\tn := len(xs)\n" +
		"\treturn n\n" +
		"}\n"

	_, file := load(t, "conditional.go", conditional)
	statement := targetAt(t, plan(t, file, annotationplan.Expressions).Requests, 5)

	var assumptions int
	for _, field := range statement.Annotation.Fields {
		if field.Label != "Assumptions" {
			continue
		}
		assumptions++
		if field.Value != assumptionLen {
			t.Errorf("the statement's Assumptions field is %q, want the shadowing assumption", field.Value)
		}
	}
	if assumptions != 1 {
		t.Fatalf("the statement states %d Assumptions fields, want one", assumptions)
	}
	group := subexpressions(t, statement)[0]
	if got := strings.Join(group.Continuations, "\n"); got != "inclusive time per execution: Θ(1) (conditional)" {
		t.Errorf("the group's continuations are %q, want the conditional tag and no repeated assumption", got)
	}

	// The same conditional expression inside an unknown whole: the enclosing
	// statement states no assumption, so the group must.
	const nested = "package demo\n" +
		"\n" +
		"import \"fmt\"\n" +
		"\n" +
		"// Report prints a length.\n" +
		"func Report(xs []int) {\n" +
		"\tfmt.Println(len(xs))\n" +
		"}\n"

	_, nestedFile := load(t, "nested-conditional.go", nested)
	unknownStatement := targetAt(t, plan(t, nestedFile, annotationplan.Expressions).Requests, 7)
	for _, field := range unknownStatement.Annotation.Fields {
		if field.Label == "Assumptions" {
			t.Error("an unknown statement states an Assumptions field no bound of its own supports")
		}
	}
	groups := subexpressions(t, unknownStatement)
	if len(groups) != 2 {
		t.Fatalf("the statement holds %d groups, want the call and the length", len(groups))
	}
	inner := groups[1]
	if inner.Value != "len(xs)" {
		t.Fatalf("the inner group carries %q, want len(xs)", inner.Value)
	}
	want := "inclusive time per execution: Θ(1) (conditional)\nassumptions: " + assumptionLen
	if got := strings.Join(inner.Continuations, "\n"); got != want {
		t.Errorf("the inner group's continuations are:\n%s\nwant:\n%s", got, want)
	}
}

// TestUnrepresentableExcerptsAreReportedNotRewritten covers the honesty rule for an
// excerpt the grammar cannot carry: the source keeps its own bytes, no group is
// invented in its place, and the omission is reported with the position it belongs
// to and the reason — on the plan, and on the target that survives.
//
// Reasoning: an expression broken across two lines is represented by rule S4 through
// the continuation lines of rule S2, and the second line of an indented Go
// continuation begins with the tab that indents it. A payload may carry no control
// character and no leading whitespace, so the serializer refuses the group. A literal
// tab inside a raw string is refused for the same reason, and it is valid Go.
func TestUnrepresentableExcerptsAreReportedNotRewritten(t *testing.T) {
	const multiline = "package demo\n" +
		"\n" +
		"// Split adds across two lines.\n" +
		"func Split(a, b int) int {\n" +
		"\ttotal := a +\n" +
		"\t\tb\n" +
		"\treturn total\n" +
		"}\n"

	_, file := load(t, "multiline.go", multiline)
	result := plan(t, file, annotationplan.Expressions)

	if len(result.Omissions) != 1 {
		t.Fatalf("the plan reported %d omissions, want one:\n%s",
			len(result.Omissions), dumpRequests(t, result.Requests))
	}
	omission := result.Omissions[0]
	if omission.Position.Line != 5 {
		t.Errorf("the omission is reported at line %d, want the expression's own line 5", omission.Position.Line)
	}
	if omission.Reason == "" {
		t.Error("the omission carries no reason")
	}
	if omission.Target == nil {
		t.Fatal("the omission carries no target node")
	}
	if got := len(result.Requests); got != 3 {
		t.Errorf("the plan holds %d requests, want 3: the source was not restructured", got)
	}

	statement := targetAt(t, result.Requests, 5)
	if groups := subexpressions(t, statement); len(groups) != 0 {
		t.Errorf("the statement carries %d groups, want none in place of the omitted excerpt", len(groups))
	}
	limitations := fieldValue(t, statement, "Limitations")
	if !strings.Contains(limitations, "line 5") {
		t.Errorf("the statement's Limitations field is %q, want it to name line 5", limitations)
	}
	if !strings.Contains(limitations, "could not be rendered") {
		t.Errorf("the statement's Limitations field is %q, want it to say the detail is missing", limitations)
	}

	// A source byte the grammar cannot carry is refused the same way.
	const controlled = "package demo\n" +
		"\n" +
		"// Mark counts a length over a raw string.\n" +
		"func Mark(a int) int {\n" +
		"\ttotal := a + len(`x\ty`)\n" +
		"\treturn total\n" +
		"}\n"

	_, controlledFile := load(t, "control.go", controlled)
	controlledResult := plan(t, controlledFile, annotationplan.Expressions)
	// The operation and the length inside it both hold the tab, so both groups are
	// refused, and the statement says so once for each.
	if len(controlledResult.Omissions) != 2 {
		t.Fatalf("the control-character fixture reported %d omissions, want two:\n%s",
			len(controlledResult.Omissions), dumpRequests(t, controlledResult.Requests))
	}
	for _, omission := range controlledResult.Omissions {
		if omission.Position.Line != 5 {
			t.Errorf("the omission is reported at line %d, want line 5", omission.Position.Line)
		}
		if !strings.Contains(omission.Reason, "control character") {
			t.Errorf("the omission's reason is %q, want it to name the control character", omission.Reason)
		}
	}
	if limitations := fieldValue(t, targetAt(t, controlledResult.Requests, 5), "Limitations"); !strings.Contains(limitations, "line 5") {
		t.Errorf("the statement's Limitations field is %q, want it to name line 5", limitations)
	}
}

// TestDeepNestingIsBoundedPerTarget covers the budget: a statement whose expression
// nests deeply carries a bounded number of groups, and every result past the budget
// is reported rather than dropped.
//
// Reasoning: a chain of additions is one result per level, so the number of groups a
// statement would carry grows with the nesting. The budget keeps one generated block
// practical, and the results it passes over are omissions with their position, which
// is what distinguishes a bounded display from a silent truncation.
func TestDeepNestingIsBoundedPerTarget(t *testing.T) {
	const src = "package demo\n" +
		"\n" +
		"// Deep adds a long chain.\n" +
		"func Deep(a int) int {\n" +
		"\treturn a + 1 + 2 + 3 + 4 + 5 + 6 + 7 + 8 + 9 + 10 + 11\n" +
		"}\n"

	_, file := load(t, "deep.go", src)
	result := plan(t, file, annotationplan.Expressions)

	statement := targetAt(t, result.Requests, 5)
	groups := subexpressions(t, statement)
	if len(groups) != 8 {
		t.Errorf("the statement carries %d groups, want the budget of 8", len(groups))
	}
	expressions := 0
	for _, r := range result.Report.Results {
		if r.Kind == analysis.TargetExpression {
			expressions++
		}
	}
	if len(result.Omissions) != expressions-len(groups) {
		t.Errorf("the plan reported %d omissions for %d expression results and %d groups, want the difference",
			len(result.Omissions), expressions, len(groups))
	}
	for _, omission := range result.Omissions {
		if omission.Position.Line != 5 || omission.Reason == "" {
			t.Errorf("the omission at line %d carries the reason %q, want line 5 and a reason",
				omission.Position.Line, omission.Reason)
		}
	}
	if limitations := fieldValue(t, statement, "Limitations"); !strings.Contains(limitations, "budget") {
		t.Errorf("the statement's Limitations field is %q, want it to name the budget", limitations)
	}
}

// TestExcerptCarriesSourceVerbatim covers what an excerpt is: the author's own bytes
// at the expression's own range, with marker-like text and non-ASCII text carried
// exactly and no reformatting, escaping, or AST rendering anywhere. It also checks
// that marker-like payload text forms no delimiter of its own, by publishing the
// result and stripping it back.
func TestExcerptCarriesSourceVerbatim(t *testing.T) {
	const src = "package demo\n" +
		"\n" +
		"// Mark builds a count out of marker-like and non-ASCII text.\n" +
		"func Mark(a int) int {\n" +
		"\tmarked := a + len(\"// gobigo:begin\")\n" +
		"\twide := a + len(\"λ\")\n" +
		"\treturn marked + wide\n" +
		"}\n"

	_, file := load(t, "verbatim.go", src)
	result := plan(t, file, annotationplan.Expressions)

	marked := subexpressions(t, targetAt(t, result.Requests, 5))
	if len(marked) != 2 {
		t.Fatalf("line 5 holds %d groups, want the operation and the length", len(marked))
	}
	if marked[0].Value != `a + len("// gobigo:begin")` {
		t.Errorf("the group carries %q, want the source verbatim", marked[0].Value)
	}
	if marked[1].Value != `len("// gobigo:begin")` {
		t.Errorf("the group carries %q, want the source verbatim", marked[1].Value)
	}
	wide := subexpressions(t, targetAt(t, result.Requests, 6))
	if len(wide) != 2 || wide[1].Value != `len("λ")` {
		t.Errorf("line 6 holds %q, want the operation and len(\"λ\")", groupValues(wide))
	}
	if marked[1].Value == wide[1].Value {
		t.Error("the two lengths carry the same text, so the fixture does not exercise the case")
	}

	dir := physicalDir(t)
	path := put(t, dir, "mark.go", src)
	report := runAnnotate(t, dir, "mark.go", annotationplan.Expressions, false)
	requireClean(t, report)
	published := get(t, path)
	if !strings.Contains(published, `// gobigo| Subexpression: a + len("// gobigo:begin")`) {
		t.Errorf("the published file does not carry the marker-like excerpt verbatim:\n%s", published)
	}
	if _, err := parser.ParseFile(token.NewFileSet(), path, published, parser.ParseComments); err != nil {
		t.Fatalf("the published file does not parse: %v", err)
	}
	stripped, err := workflow.Strip(dir, []string{"mark.go"}, false)
	if err != nil {
		t.Fatalf("Strip: %v", err)
	}
	requireClean(t, stripped)
	if got := get(t, path); got != src {
		t.Errorf("the round trip =\n%q\nwant\n%q", got, src)
	}
}

// TestPublishedLevelsRoundTripByteForByte covers the two new levels through the real
// lifecycle: the published bytes are exactly the planned annotations at the target's
// own indentation, a second run writes nothing, and stripping restores the original.
// It runs over the line-ending, byte-order-mark, and final-newline shapes the
// specification requires to survive, because an excerpt is read from those bytes.
func TestPublishedLevelsRoundTripByteForByte(t *testing.T) {
	levels := []struct {
		name   string
		detail annotationplan.Detail
		want   string
	}{
		{"expressions", annotationplan.Expressions, sumExpressions},
		{"educational", annotationplan.Educational, sumEducational},
	}
	// The generated lines are the plan's own, so a shape whose line endings differ
	// still has to carry every one of them.
	planned := make([][]string, len(levels))
	for i, level := range levels {
		planned[i] = plannedLines(t, addFixture, level.detail)
	}

	for _, shape := range []struct {
		name string
		src  string
	}{
		{"lf", addFixture},
		{"crlf", crlf(addFixture)},
		{"bom", "\ufeff" + addFixture},
		{"no-final-newline", strings.TrimSuffix(addFixture, "\n")},
	} {
		for i, level := range levels {
			t.Run(shape.name+"/"+level.name, func(t *testing.T) {
				dir := physicalDir(t)
				path := put(t, dir, "demo.go", shape.src)

				report := runAnnotate(t, dir, "demo.go", level.detail, false)
				requireClean(t, report)
				published := get(t, path)
				if shape.name == "lf" && published != level.want {
					t.Errorf("published bytes =\n%q\nwant\n%q", published, level.want)
				}
				for _, want := range planned[i] {
					if !strings.Contains(published, want) {
						t.Errorf("the published file does not carry the planned line %q:\n%s", want, published)
					}
				}

				second := runAnnotate(t, dir, "demo.go", level.detail, false)
				requireClean(t, second)
				if second.Files[0].Changed {
					t.Error("Changed = true on the second run, want false")
				}

				stripped, err := workflow.Strip(dir, []string{"demo.go"}, false)
				if err != nil {
					t.Fatalf("Strip: %v", err)
				}
				requireClean(t, stripped)
				if got := get(t, path); got != shape.src {
					t.Errorf("the round trip is not byte-exact:\n%q\nwant\n%q", got, shape.src)
				}
			})
		}
	}
}

// TestLineEndingsNeverChangeTheMapping covers the shapes a file's bytes arrive in:
// CRLF endings, a byte order mark, and no final newline. An excerpt is read from
// those bytes, so the same program must plan the same thing in every shape — the
// same targets, the same fields, and the same omissions with the same reasons.
//
// A carriage return ends a line in a CRLF file rather than being content of one, so
// treating it as content would report a different finding — and a different refusal
// reason — for the same source.
func TestLineEndingsNeverChangeTheMapping(t *testing.T) {
	// An operation broken across two lines is the shape an excerpt is split from, so
	// it is the shape a carriage return would reach a payload through.
	const multiline = "package demo\n" +
		"\n" +
		"// Split adds across two lines.\n" +
		"func Split(a, b int) int {\n" +
		"\ttotal := a +\n" +
		"\t\tb\n" +
		"\treturn total\n" +
		"}\n"

	_, lf := load(t, "endings-lf.go", multiline)
	want := describePlan(t, plan(t, lf, annotationplan.Expressions))
	if len(want) == 0 {
		t.Fatal("the LF form planned nothing, so the comparison is vacuous")
	}

	for _, shape := range []struct {
		name string
		src  string
	}{
		{"crlf", crlf(multiline)},
		{"bom", "\ufeff" + multiline},
		{"no-final-newline", strings.TrimSuffix(multiline, "\n")},
	} {
		t.Run(shape.name, func(t *testing.T) {
			_, file := load(t, "endings-"+shape.name+".go", shape.src)
			if got := describePlan(t, plan(t, file, annotationplan.Expressions)); got != want {
				t.Errorf("the %s shape does not plan what the LF form plans:\n%s\nwant:\n%s",
					shape.name, got, want)
			}
		})
	}
}

// TestLevelTransitionsThroughTheNewLevels covers what a level change owes the reader
// across the two new levels: each run replaces the annotation set, no target ever
// carries two units, and narrowing back reproduces the narrower level's bytes.
func TestLevelTransitionsThroughTheNewLevels(t *testing.T) {
	dir := physicalDir(t)
	path := put(t, dir, "demo.go", addFixture)

	steps := []struct {
		detail annotationplan.Detail
		want   string
		// units is how many generated blocks the level produces: the declaration
		// summary, and one block per statement that carries expression detail or
		// reasoning.
		units int
	}{
		{annotationplan.Statements, addStatements, 1},
		{annotationplan.Expressions, sumExpressions, 2},
		{annotationplan.Educational, sumEducational, 3},
		{annotationplan.Expressions, sumExpressions, 2},
		{annotationplan.Statements, addStatements, 1},
	}
	for _, step := range steps {
		report := runAnnotate(t, dir, "demo.go", step.detail, false)
		requireClean(t, report)
		if got := get(t, path); got != step.want {
			t.Fatalf("the %s run published:\n%q\nwant\n%q", step.detail, got, step.want)
		}
		if count := strings.Count(get(t, path), "// gobigo:begin"); count != step.units {
			t.Errorf("the %s run holds %d begin markers, want %d", step.detail, count, step.units)
		}
	}
}

// TestGeneratedAnnotationsNeverBecomeDocumentation covers the documentation guarantee
// at the new levels: a block placed above a documented declaration stays separate
// from it, and no generated line joins the Doc the parser associates.
func TestGeneratedAnnotationsNeverBecomeDocumentation(t *testing.T) {
	dir := physicalDir(t)
	path := put(t, dir, "demo.go", addFixture)

	for _, detail := range []annotationplan.Detail{annotationplan.Expressions, annotationplan.Educational} {
		if report := runAnnotate(t, dir, "demo.go", detail, false); report.Failed() {
			t.Fatalf("the %s run failed: %v", detail, report.Files[0].Err)
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), path, get(t, path), parser.ParseComments)
		if err != nil {
			t.Fatalf("parse the published file: %v", err)
		}
		for _, decl := range parsed.Decls {
			funcDecl, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			if funcDecl.Doc == nil {
				t.Errorf("the %s run left %s without its documentation", detail, funcDecl.Name.Name)
				continue
			}
			if !strings.Contains(funcDecl.Doc.Text(), "Add sums two counts") {
				t.Errorf("the %s run changed the Doc of %s to %q", detail, funcDecl.Name.Name, funcDecl.Doc.Text())
			}
			for _, comment := range funcDecl.Doc.List {
				if strings.HasPrefix(comment.Text, "// gobigo") {
					t.Errorf("the %s run put a generated line into the Doc of %s: %s",
						detail, funcDecl.Name.Name, comment.Text)
				}
			}
		}
	}
}

// TestPlanIsDeterministicAcrossCalls covers determinism at the new levels: repeated
// plans over one file produce the same requests and the same omissions in the same
// order, so a refresh compares bytes rather than rearranging them.
func TestPlanIsDeterministicAcrossCalls(t *testing.T) {
	_, file := load(t, "determinism.go", addFixture)

	var first, second string
	for i := 0; i < 2; i++ {
		if got := describePlan(t, plan(t, file, annotationplan.Educational)); i == 0 {
			first = got
			continue
		} else {
			second = got
		}
	}
	if first == "" {
		t.Fatal("the plan produced nothing, so determinism is untested")
	}
	if first != second {
		t.Errorf("two plans over one file differ:\n%s\n%s", first, second)
	}
}

// describePlan renders what a plan decided: every request with the lines it renders
// to, and every omission with the position and reason it belongs to. Two plans that
// agree on this string agree on everything a consumer acts on.
func describePlan(t *testing.T, result annotationplan.PlanResult) string {
	t.Helper()
	var out strings.Builder
	for _, request := range result.Requests {
		out.WriteString(describeRequest(request) + "\n")
		for _, line := range render(t, request) {
			out.WriteString(line + "\n")
		}
	}
	for _, omission := range result.Omissions {
		out.WriteString("omission at line " + strconv.Itoa(omission.Position.Line) + ": " + omission.Reason + "\n")
	}
	return out.String()
}

// subexpressions returns the Subexpression fields of one request, in the order the
// plan supplied them.
func subexpressions(t *testing.T, request annotate.Request) []annotate.Field {
	t.Helper()
	var out []annotate.Field
	for _, field := range request.Annotation.Fields {
		if field.Label == "Subexpression" {
			out = append(out, field)
		}
	}
	return out
}

// fieldValue returns one field's value, and fails the test when the request does not
// carry it.
func fieldValue(t *testing.T, request annotate.Request, label string) string {
	t.Helper()
	for _, field := range request.Annotation.Fields {
		if field.Label == label {
			return field.Value
		}
	}
	t.Fatalf("the request for line %d carries no %q field", request.Target.Range.Start.Line, label)
	return ""
}

// groupValues renders group values for a failure message.
func groupValues(groups []annotate.Field) []string {
	out := make([]string, 0, len(groups))
	for _, group := range groups {
		out = append(out, group.Value)
	}
	return out
}

// crlf returns src with every line ending rewritten to CRLF.
func crlf(src string) string {
	return strings.ReplaceAll(src, "\n", "\r\n")
}

// plannedLines returns the annotation lines the plan produces for one source at one
// level, so a round trip can be checked against the plan itself.
func plannedLines(t *testing.T, src string, detail annotationplan.Detail) []string {
	t.Helper()
	snapshots, err := source.Load([]string{writeFixture(t, "planned.go", src)})
	if err != nil {
		t.Fatalf("load the planned source: %v", err)
	}
	file := syntax.Discover(snapshots)[0]
	if !file.Complete {
		t.Fatalf("the planned source did not parse completely: %v", file.Diagnostics)
	}
	result := plan(t, file, detail)
	var out []string
	for _, request := range result.Requests {
		out = append(out, render(t, request)...)
	}
	return out
}
