package annotate_test

import (
	"go/ast"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// These tests reproduce and pin the placement defects found by independent
// architectural review of M1.3B, plus the local-declaration defect of finding 3.
// Each fixture is constructed independently and each assertion is written against
// the placement rules of the specification, never against the planner's output.

// nodeWhere returns the first discovered node satisfying pred, failing the test
// when none does. It receives the discovered node so a predicate can inspect the
// structural relationships discovery records.
func nodeWhere(t *testing.T, file syntax.File, pred func(*syntax.Node) bool) *syntax.Node {
	t.Helper()
	for _, n := range file.Nodes {
		if pred(n) {
			return n
		}
	}
	t.Fatalf("no discovered node satisfies the predicate")
	return nil
}

// isAssign reports whether a discovered node is an assignment statement.
func isAssign(n *syntax.Node) bool {
	_, ok := n.Node.(*ast.AssignStmt)
	return ok
}

// isDeclStmt reports whether a discovered node is a declaration statement.
func isDeclStmt(n *syntax.Node) bool { return isKind[*ast.DeclStmt](n.Node) }

// underFuncLit reports whether a discovered node lies inside a function literal.
func underFuncLit(n *syntax.Node) bool {
	for p := n.Parent; p != nil; p = p.Parent {
		if _, ok := p.Node.(*ast.FuncLit); ok {
			return true
		}
	}
	return false
}

// underNodeKind reports whether a discovered node lies inside an ancestor of kind T.
func underNodeKind[T ast.Node](n *syntax.Node) bool {
	for p := n.Parent; p != nil; p = p.Parent {
		if _, ok := p.Node.(T); ok {
			return true
		}
	}
	return false
}

// parentIsNodeKind reports whether a discovered node's immediate parent is of kind T.
func parentIsNodeKind[T ast.Node](n *syntax.Node) bool {
	if n.Parent == nil {
		return false
	}
	_, ok := n.Parent.Node.(T)
	return ok
}

// TestInsertSkipsStatementOfLabeledStatement pins rule P10: a label and its
// statement are one unit, so an annotation is never inserted between them.
func TestInsertSkipsStatementOfLabeledStatement(t *testing.T) {
	src := "package p\n\nfunc F() {\nloop:\n\tx := 1\n\t_ = x\n}\n"
	snap, file := discoverOne(t, src)
	requireParsed(t, file)

	target := nodeWhere(t, file, func(n *syntax.Node) bool {
		return isAssign(n) && parentIsNodeKind[*ast.LabeledStmt](n)
	})

	res := runInsert(t, snap, file, []annotate.Request{
		{Target: target, Annotation: compact(field("Time", "O(1)"))},
	})
	if len(res.Plan.Placements) != 0 {
		t.Errorf("placements = %d, want 0: an annotation must never be inserted between a label and its statement (P10)",
			len(res.Plan.Placements))
	}
	requireSkipReason(t, res, "label")
}

// TestInsertSkipsStatementSharingLineInCaseClause pins rule P9 inside a switch
// case: a line carrying several statements is never annotated per statement.
func TestInsertSkipsStatementSharingLineInCaseClause(t *testing.T) {
	src := "package p\n\nfunc F() {\n\tswitch x {\n\tcase 1:\n\t\ta := 1; b := 2\n\t\t_ = a\n\t\t_ = b\n\t}\n}\n"
	snap, file := discoverOne(t, src)
	requireParsed(t, file)

	target := nodeWhere(t, file, func(n *syntax.Node) bool {
		return isAssign(n) && parentIsNodeKind[*ast.CaseClause](n)
	})

	res := runInsert(t, snap, file, []annotate.Request{
		{Target: target, Annotation: compact(field("Time", "O(1)"))},
	})
	if len(res.Plan.Placements) != 0 {
		t.Errorf("placements = %d, want 0: the line carries another statement, so it is never split per statement (P9)",
			len(res.Plan.Placements))
	}
	requireSkipReason(t, res, "shares its physical line")
}

// TestInsertSkipsStatementSharingLineInCommClause pins the same rule inside a
// select communication clause, whose body is not an ast.BlockStmt.
func TestInsertSkipsStatementSharingLineInCommClause(t *testing.T) {
	src := "package p\n\nfunc F() {\n\tselect {\n\tcase <-a:\n\t\tv := 1; _ = v\n\t}\n}\n"
	snap, file := discoverOne(t, src)
	requireParsed(t, file)

	target := nodeWhere(t, file, func(n *syntax.Node) bool {
		return isAssign(n) && parentIsNodeKind[*ast.CommClause](n)
	})

	res := runInsert(t, snap, file, []annotate.Request{
		{Target: target, Annotation: compact(field("Time", "O(1)"))},
	})
	if len(res.Plan.Placements) != 0 {
		t.Errorf("placements = %d, want 0: a communication clause body is never split per statement (P9)",
			len(res.Plan.Placements))
	}
	requireSkipReason(t, res, "shares its physical line")
}

// TestInsertSkipsTargetAfterBlockLineDirective pins that a block-form line
// directive governs the region below it exactly as a line comment does.
func TestInsertSkipsTargetAfterBlockLineDirective(t *testing.T) {
	src := "package p\n\n/*line generated.go:1*/\n\nfunc F() {\n\tx := 1\n\t_ = x\n}\n"
	snap, file := discoverOne(t, src)
	requireParsed(t, file)

	target := nodeWhere(t, file, isAssign)

	res := runInsert(t, snap, file, []annotate.Request{
		{Target: target, Annotation: compact(field("Time", "O(1)"))},
	})
	if len(res.Plan.Placements) != 0 {
		t.Errorf("placements = %d, want 0: a block-form line directive governs the region below it",
			len(res.Plan.Placements))
	}
	requireSkipReason(t, res, "line directive")
}

// TestInsertSkipsStatementInClosureInsideControlHeader pins that the conservative
// control-header exclusion covers a closure appearing inside a range-loop header.
func TestInsertSkipsStatementInClosureInsideControlHeader(t *testing.T) {
	src := "package p\n\nfunc F() {\n\tfor x := range func() chan int {\n\t\tc := make(chan int)\n\t\tclose(c)\n\t\treturn c\n\t}() {\n\t\t_ = x\n\t}\n}\n"
	snap, file := discoverOne(t, src)
	requireParsed(t, file)

	target := nodeWhere(t, file, func(n *syntax.Node) bool {
		return isAssign(n) && underFuncLit(n) && underNodeKind[*ast.RangeStmt](n)
	})

	res := runInsert(t, snap, file, []annotate.Request{
		{Target: target, Annotation: compact(field("Time", "O(1)"))},
	})
	if len(res.Plan.Placements) != 0 {
		t.Errorf("placements = %d, want 0: a closure inside a control-structure header is never an insertion point (P2, section 5.4a)",
			len(res.Plan.Placements))
	}
	requireSkipReason(t, res, "control-structure header")
}

// TestPlanAnnotationsRejectsStaleDiscovery pins that the exposed planning entry
// point validates the discovery result it is given, rather than trusting it.
func TestPlanAnnotationsRejectsStaleDiscovery(t *testing.T) {
	first := "package p\n\nfunc F() {\n\tx := 1\n\t_ = x\n}\n"
	second := "package p\n\nfunc G() {\n\ty := 2\n\t_ = y\n}\n"

	snap := source.Snapshot{Path: syntheticPath, Data: []byte(first)}
	files := syntax.Discover([]source.Snapshot{snap})
	if len(files) != 1 || !files[0].Complete {
		t.Fatalf("fixture does not discover completely")
	}
	file := files[0]

	target := nodeWhere(t, file, isAssign)
	requests := []annotate.Request{
		{Target: target, Annotation: compact(field("Time", "O(1)"))},
	}

	// The discovery result was produced from different bytes, so its positions and
	// nodes describe another snapshot and planning against these bytes is refused.
	plan, err := annotate.PlanAnnotations([]byte(second), file, requests)
	if err == nil {
		t.Errorf("PlanAnnotations accepted a discovery result that does not match the snapshot; produced %d placements",
			len(plan.Placements))
	}

	// An incomplete discovery result is refused as well.
	if _, err := annotate.PlanAnnotations([]byte(first), syntax.File{}, requests); err == nil {
		t.Errorf("PlanAnnotations accepted an incomplete discovery result")
	}
}

// TestInsertLocalDeclarationKeepsSafeRequests pins finding 3: requesting a
// compact annotation for a local declaration must not refuse the whole
// transformation. The declaration is skipped or safely separated, and the other
// safe request is still placed.
func TestInsertLocalDeclarationKeepsSafeRequests(t *testing.T) {
	src := "package p\n\nfunc F() {\n\tvar x = 1\n\t_ = x\n}\n"
	snap, file := discoverOne(t, src)
	requireParsed(t, file)

	decl := nodeWhere(t, file, isDeclStmt)
	stmt := nodeWhere(t, file, isAssign)

	res := runInsert(t, snap, file, []annotate.Request{
		{Target: decl, Annotation: compact(field("Time", "O(1)"))},
		{Target: stmt, Annotation: compact(field("Additional space", "O(1)"))},
	})
	if res.Outcome != annotate.OutcomeInserted {
		t.Fatalf("Outcome = %v, want OutcomeInserted (reason %q)", res.Outcome, res.Reason)
	}
	if len(res.Plan.Placements) != 1 {
		t.Errorf("placements = %d, want 1: the safe statement request must still be placed",
			len(res.Plan.Placements))
	}
	requireSkipReason(t, res, "declaration")
}

// TestInsertLocalDeclarationWithSeparatedSummary pins that a local declaration
// can receive a safely separated summary when the caller asks for the form a
// declaration target requires.
func TestInsertLocalDeclarationWithSeparatedSummary(t *testing.T) {
	src := "package p\n\nfunc F() {\n\tvar x = 1\n\t_ = x\n}\n"
	snap, file := discoverOne(t, src)
	requireParsed(t, file)

	decl := nodeWhere(t, file, isDeclStmt)

	res := runInsert(t, snap, file, []annotate.Request{
		{Target: decl, Annotation: summary(field("Time", "O(1)"))},
	})
	if res.Outcome != annotate.OutcomeInserted {
		t.Fatalf("Outcome = %v, want OutcomeInserted (reason %q)", res.Outcome, res.Reason)
	}
	if len(res.Plan.Placements) != 1 {
		t.Errorf("placements = %d, want 1", len(res.Plan.Placements))
	}
	requireRoundTrip(t, snap, res)
}

// TestInsertLocalDeclarationWithDocKeepsGroup pins the local-declaration documentation
// defect: a declaration statement's leading comment group lives on the GenDecl the
// DeclStmt wraps, so reading the group from the statement alone reported no group and
// anchored the summary directly above the declaration — the one position that joins the
// group. The summary is placed above the entire group, the developer comment keeps its
// association, and the independent assignment annotation is preserved.
func TestInsertLocalDeclarationWithDocKeepsGroup(t *testing.T) {
	src := "package p\n\nfunc F() {\n\t// developer note\n\tvar x = 1\n\t_ = x\n}\n"
	snap, file := discoverOne(t, src)
	requireParsed(t, file)

	decl := nodeWhere(t, file, isDeclStmt)
	stmt := nodeWhere(t, file, isAssign)

	res := runInsert(t, snap, file, []annotate.Request{
		{Target: decl, Annotation: summary(field("Time", "O(1)"))},
		{Target: stmt, Annotation: compact(field("Additional space", "O(1)"))},
	})
	if res.Outcome != annotate.OutcomeInserted {
		t.Fatalf("Outcome = %v, want OutcomeInserted (reason %q)", res.Outcome, res.Reason)
	}

	// The summary sits above the whole leading comment group, and the generated
	// separator blank line is what keeps it from becoming the declaration's
	// documentation. The independent assignment annotation is still placed.
	want := "package p\n\nfunc F() {\n" +
		"\t// gobigo:begin\n" +
		"\t// gobigo| Time: O(1)\n" +
		"\t// gobigo:end:sep\n" +
		"\n" +
		"\t// developer note\n" +
		"\tvar x = 1\n" +
		"\t// gobigo Additional space: O(1)\n" +
		"\t_ = x\n" +
		"}\n"
	requireAnnotated(t, res, want)
	requireRoundTrip(t, snap, res)
}

// TestInsertLocalDeclarationWithDocGroupPlacesAboveWholeGroup pins that every comment of
// a leading group stays below the summary: the insertion is above the entire group, not
// inside it, so the group remains the declaration's documentation.
func TestInsertLocalDeclarationWithDocGroupPlacesAboveWholeGroup(t *testing.T) {
	src := "package p\n\nfunc F() {\n\t// one\n\t// two\n\tvar x = 1\n\t_ = x\n}\n"
	snap, file := discoverOne(t, src)
	requireParsed(t, file)

	decl := nodeWhere(t, file, isDeclStmt)

	res := runInsert(t, snap, file, []annotate.Request{
		{Target: decl, Annotation: summary(field("Time", "O(1)"))},
	})
	if res.Outcome != annotate.OutcomeInserted {
		t.Fatalf("Outcome = %v, want OutcomeInserted (reason %q)", res.Outcome, res.Reason)
	}

	want := "package p\n\nfunc F() {\n" +
		"\t// gobigo:begin\n" +
		"\t// gobigo| Time: O(1)\n" +
		"\t// gobigo:end:sep\n" +
		"\n" +
		"\t// one\n" +
		"\t// two\n" +
		"\tvar x = 1\n" +
		"\t_ = x\n" +
		"}\n"
	requireAnnotated(t, res, want)
	requireRoundTrip(t, snap, res)
}

// TestInsertSkipsStatementInCallArgument pins the first excluded interior of
// specification section 5.4a: a function literal occupying a call's argument list hosts
// a statement list, but every line inside it is inside the argument list and never an
// insertion point. Legitimate statement placement elsewhere in the same source is
// retained.
func TestInsertSkipsStatementInCallArgument(t *testing.T) {
	src := "package p\n\nfunc G() {\n\tRegister(func() {\n\t\tv := 1\n\t\t_ = v\n\t})\n\tz := 3\n\t_ = z\n}\n"
	snap, file := discoverOne(t, src)
	requireParsed(t, file)

	var reqs []annotate.Request
	for _, n := range file.Nodes {
		if isAssign(n) {
			reqs = append(reqs, annotate.Request{Target: n, Annotation: compact(field("Time", "O(1)"))})
		}
	}

	res := runInsert(t, snap, file, reqs)
	if res.Outcome != annotate.OutcomeInserted {
		t.Fatalf("Outcome = %v, want OutcomeInserted (reason %q)", res.Outcome, res.Reason)
	}
	requireSkipReason(t, res, "call argument list")

	// The statements inside the argument are untouched; the statements of the
	// enclosing body keep their annotations.
	want := "package p\n\nfunc G() {\n\tRegister(func() {\n\t\tv := 1\n\t\t_ = v\n\t})\n" +
		"\t// gobigo Time: O(1)\n\tz := 3\n" +
		"\t// gobigo Time: O(1)\n\t_ = z\n}\n"
	requireAnnotated(t, res, want)
	requireRoundTrip(t, snap, res)
}

// TestInsertSkipsStatementInCompositeLiteral pins the second excluded interior: the
// element list of a composite literal is never an insertion point, including the body
// of a function literal a literal supplies as an element.
func TestInsertSkipsStatementInCompositeLiteral(t *testing.T) {
	src := "package p\n\nfunc G() {\n\ts := []func(){\n\t\tfunc() {\n\t\t\tw := 2\n\t\t\t_ = w\n\t\t},\n\t}\n\t_ = s\n}\n"
	snap, file := discoverOne(t, src)
	requireParsed(t, file)

	var reqs []annotate.Request
	for _, n := range file.Nodes {
		if isAssign(n) {
			reqs = append(reqs, annotate.Request{Target: n, Annotation: compact(field("Time", "O(1)"))})
		}
	}

	res := runInsert(t, snap, file, reqs)
	if res.Outcome != annotate.OutcomeInserted {
		t.Fatalf("Outcome = %v, want OutcomeInserted (reason %q)", res.Outcome, res.Reason)
	}
	requireSkipReason(t, res, "composite literal")

	// The literal's element supplies no insertion point. The assignment that holds the
	// literal is a statement of the enclosing body, and its first line is a legitimate
	// insertion point, so it keeps its annotation; the statement after the literal does too.
	want := "package p\n\nfunc G() {\n" +
		"\t// gobigo Time: O(1)\n" +
		"\ts := []func(){\n" +
		"\t\tfunc() {\n" +
		"\t\t\tw := 2\n" +
		"\t\t\t_ = w\n" +
		"\t\t},\n" +
		"\t}\n" +
		"\t// gobigo Time: O(1)\n\t_ = s\n}\n"
	requireAnnotated(t, res, want)
	requireRoundTrip(t, snap, res)
}

// TestInsertSkipsStatementInKeyValuePair pins the composite-literal key/value interior:
// a map literal's value list is a composite literal's element list, so the body of a
// function literal a pair supplies is never an insertion point.
func TestInsertSkipsStatementInKeyValuePair(t *testing.T) {
	src := "package p\n\nvar M = map[string]func(){\n\t\"a\": func() {\n\t\tv := 1\n\t\t_ = v\n\t},\n}\n"
	snap, file := discoverOne(t, src)
	requireParsed(t, file)

	var reqs []annotate.Request
	for _, n := range file.Nodes {
		if isAssign(n) {
			reqs = append(reqs, annotate.Request{Target: n, Annotation: compact(field("Time", "O(1)"))})
		}
	}

	res := runInsert(t, snap, file, reqs)
	requireNoPlacement(t, res)
	requireSkipReason(t, res, "composite literal")
	requireUnchangedBytes(t, snap, res)
}

// TestInsertSkipsStatementInCaseClauseExpression pins the third excluded interior: a
// case clause's expression list is never an insertion point, including the body of a
// function literal the expression list calls. Legitimate statement placement elsewhere
// in the same source is retained.
func TestInsertSkipsStatementInCaseClauseExpression(t *testing.T) {
	src := "package p\n\nfunc G() {\n\tswitch {\n\tcase func() bool {\n\t\tu := true\n\t\treturn u\n\t}():\n\t\t_ = u\n\t}\n\tz := 3\n\t_ = z\n}\n"
	snap, file := discoverOne(t, src)
	requireParsed(t, file)

	var reqs []annotate.Request
	for _, n := range file.Nodes {
		if isAssign(n) {
			reqs = append(reqs, annotate.Request{Target: n, Annotation: compact(field("Time", "O(1)"))})
		}
	}

	res := runInsert(t, snap, file, reqs)
	if res.Outcome != annotate.OutcomeInserted {
		t.Fatalf("Outcome = %v, want OutcomeInserted (reason %q)", res.Outcome, res.Reason)
	}
	requireSkipReason(t, res, "case clause's expression list")

	// The closure body inside the case expression is untouched; the clause's own
	// statement list and the statements after the switch keep their annotations.
	want := "package p\n\nfunc G() {\n\tswitch {\n\tcase func() bool {\n\t\tu := true\n" +
		"\t\treturn u\n\t}():\n" +
		"\t\t// gobigo Time: O(1)\n\t\t_ = u\n\t}\n" +
		"\t// gobigo Time: O(1)\n\tz := 3\n" +
		"\t// gobigo Time: O(1)\n\t_ = z\n}\n"
	requireAnnotated(t, res, want)
	requireRoundTrip(t, snap, res)
}

// TestInsertPlacesStatementInClosureValuePosition pins that the excluded-interior rule
// is scoped to the interior a function literal occupies, not to function literals in
// general: a literal in a value position hosts statements that are still placed.
func TestInsertPlacesStatementInClosureValuePosition(t *testing.T) {
	src := "package p\n\nfunc G() {\n\tf := func() {\n\t\tv := 1\n\t\t_ = v\n\t}\n\t_ = f\n}\n"
	snap, file := discoverOne(t, src)
	requireParsed(t, file)

	var reqs []annotate.Request
	for _, n := range file.Nodes {
		if isAssign(n) {
			reqs = append(reqs, annotate.Request{Target: n, Annotation: compact(field("Time", "O(1)"))})
		}
	}

	res := runInsert(t, snap, file, reqs)
	if len(res.Plan.Skips) != 0 {
		t.Errorf("skips = %d, want 0: a function literal in a value position is not an excluded interior",
			len(res.Plan.Skips))
		for _, s := range res.Plan.Skips {
			t.Errorf("  skip: %s", s.Reason)
		}
	}
	if res.Outcome != annotate.OutcomeInserted {
		t.Fatalf("Outcome = %v, want OutcomeInserted (reason %q)", res.Outcome, res.Reason)
	}
	requireRoundTrip(t, snap, res)
}
