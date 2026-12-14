package exemption_test

import (
	"go/ast"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/exemption"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// fixture is one source string discovered once, so the nodes a test holds are the
// very nodes recognition bound: a second parse would build a second tree and no
// identity would match.
type fixture struct {
	src  string
	file syntax.File
}

// discover parses one source string exactly as a check does: the snapshot's bytes
// and the discovery result of those same bytes.
func discover(t *testing.T, src string) fixture {
	t.Helper()
	snapshot := source.Snapshot{Path: "/tmp/gobigo/exemption/test.go", Data: []byte(src)}
	file := syntax.Discover([]source.Snapshot{snapshot})[0]
	if !file.Complete {
		t.Fatalf("the fixture does not parse completely")
	}
	return fixture{src: src, file: file}
}

// recognize recognizes the fixture's directives.
func (f fixture) recognize() exemption.Result {
	snapshot := source.Snapshot{Path: "/tmp/gobigo/exemption/test.go", Data: []byte(f.src)}
	return exemption.Recognize(snapshot, f.file)
}

// declaration finds the top-level function or method declaration with a given
// name, as the discovery result holds it.
func (f fixture) declaration(t *testing.T, name string) *ast.FuncDecl {
	t.Helper()
	for _, node := range f.file.Nodes {
		decl, ok := node.Node.(*ast.FuncDecl)
		if ok && decl.Name.Name == name {
			return decl
		}
	}
	t.Fatalf("no declaration named %q in the fixture", name)
	return nil
}

// statement finds the statement that begins on a physical line, as the discovery
// result holds it.
func (f fixture) statement(t *testing.T, line int) ast.Stmt {
	t.Helper()
	for _, node := range f.file.Nodes {
		stmt, ok := node.Node.(ast.Stmt)
		if !ok {
			continue
		}
		if position := f.file.Physical(stmt.Pos()); position.Line == line {
			return stmt
		}
	}
	t.Fatalf("no statement begins on line %d", line)
	return nil
}

func problems(result exemption.Result) []string {
	out := make([]string, 0, len(result.Problems))
	for _, problem := range result.Problems {
		out = append(out, problem.Message)
	}
	return out
}

// TestDocGroupExcludesAWholeDeclaration covers the first documented granularity: a
// directive in a parser-attached doc group excludes the whole function or method,
// whether the group holds only the directive or a doc comment as well.
func TestDocGroupExcludesAWholeDeclaration(t *testing.T) {
	src := "package demo\n\n" +
		"// Audit audits rows.\n" +
		"//gobigo:skip-check external system requires the full audit\n" +
		"func Audit(rows []int) {\n" +
		"\tfor _, row := range rows {\n" +
		"\t\t_ = row\n" +
		"\t}\n" +
		"}\n\n" +
		"//gobigo:skip-check the vendor API is opaque\n" +
		"func Bare() int { return 1 }\n"

	fixture := discover(t, src)
	result := fixture.recognize()
	if len(result.Problems) != 0 {
		t.Fatalf("problems = %v, want none", problems(result))
	}
	audit := fixture.declaration(t, "Audit")
	whole, ok := result.Whole[audit]
	if !ok {
		t.Fatal("Audit is not excluded, want the doc-group directive to exclude it")
	}
	if whole.Reason != "external system requires the full audit" {
		t.Errorf("reason = %q, want the developer's own text", whole.Reason)
	}
	if whole.Line != 4 {
		t.Errorf("line = %d, want 4, the physical line of the directive", whole.Line)
	}
	if _, ok := result.Whole[fixture.declaration(t, "Bare")]; !ok {
		t.Error("Bare is not excluded, want a doc group of only a directive to exclude it")
	}
	if len(result.Statements) != 0 {
		t.Errorf("statements = %v, want none for declaration-granularity directives", result.Statements)
	}
}

// TestStatementExcludesOneDirectStatement covers the second granularity: a
// directive immediately above one direct statement excludes that statement only.
func TestStatementExcludesOneDirectStatement(t *testing.T) {
	src := "package demo\n\n" +
		"func Save(rows []int) int {\n" +
		"\t//gobigo:skip-check stable ordering is required by the export format\n" +
		"\tsaveRows(rows)\n" +
		"\treturn 1\n" +
		"}\n"

	fixture := discover(t, src)
	result := fixture.recognize()
	if len(result.Problems) != 0 {
		t.Fatalf("problems = %v, want none", problems(result))
	}
	if len(result.Whole) != 0 {
		t.Error("Save is excluded wholly, want only its one direct statement excluded")
	}
	target := fixture.statement(t, 5)
	excluded, ok := result.Statements[target]
	if !ok {
		t.Fatal("the saveRows statement is not excluded")
	}
	if excluded.Reason != "stable ordering is required by the export format" {
		t.Errorf("reason = %q, want the developer's own text", excluded.Reason)
	}
	if excluded.Line != 4 {
		t.Errorf("line = %d, want 4", excluded.Line)
	}
	if excluded.Function == nil || excluded.Function.Name.Name != "Save" {
		t.Error("the excluded statement does not report the function whose body holds it")
	}
	// The return statement beside it is untouched: the directive excludes one
	// statement, not the body.
	if _, untouched := result.Statements[fixture.statement(t, 6)]; untouched {
		t.Error("the return statement is excluded, want only the marked statement")
	}
}

// TestAMarkedLoopIsOneStatementIncludingItsBody covers the rule that a directly
// marked whole loop is one statement, body included, and that a statement nested
// inside it is not separately exemptable.
func TestAMarkedLoopIsOneStatementIncludingItsBody(t *testing.T) {
	src := "package demo\n\n" +
		"func Walk(rows []int) {\n" +
		"\t//gobigo:skip-check the audit has to visit every row\n" +
		"\tfor _, row := range rows {\n" +
		"\t\t//gobigo:skip-check nested work is never exempt\n" +
		"\t\t_ = row\n" +
		"\t}\n" +
		"}\n"

	fixture := discover(t, src)
	result := fixture.recognize()
	if len(result.Whole) != 0 {
		t.Error("a statement directive excluded a whole declaration")
	}
	if _, ok := result.Statements[fixture.statement(t, 5)]; !ok {
		t.Error("the marked loop is not excluded")
	}
	if len(result.Problems) != 1 {
		t.Fatalf("problems = %v, want exactly the nested attempt reported", problems(result))
	}
	if result.Problems[0].Line != 6 {
		t.Errorf("problem line = %d, want 6, the nested directive's own line", result.Problems[0].Line)
	}
	if !strings.Contains(result.Problems[0].Message, "nested") {
		t.Errorf("problem message = %q, want it to say the directive is nested", result.Problems[0].Message)
	}
}

// TestADirectiveBindsToTheDirectStatementItMarks covers the binding of a marked
// loop, which is one statement including its body, in the shapes a real file
// writes it in: a header carrying an initializer and a post statement, and the
// whole loop on one line. Those initializer, post, and body statements are
// descendants of the loop, not siblings of it, so none of them makes the directive
// ambiguous or takes the binding away from the loop.
func TestADirectiveBindsToTheDirectStatementItMarks(t *testing.T) {
	tests := []struct {
		name string
		src  string
		// marked is the physical line the loop statement opens on.
		line int
	}{
		{
			name: "a header with an initializer and a post statement",
			src: "package demo\n\n" +
				"func Work(n int) int {\n" +
				"\t//gobigo:skip-check mandatory traversal\n" +
				"\tfor i := 0; i < n; i++ {\n" +
				"\t\tn--\n" +
				"\t}\n" +
				"\treturn n\n" +
				"}\n",
			line: 5,
		},
		{
			name: "the whole loop on one line",
			src: "package demo\n\n" +
				"func Work(n int) int {\n" +
				"\t//gobigo:skip-check mandatory traversal\n" +
				"\tfor n > 0 { n-- }\n" +
				"\treturn n\n" +
				"}\n",
			line: 5,
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := discover(t, testCase.src)
			result := fixture.recognize()
			if len(result.Problems) != 0 {
				t.Fatalf("problems = %v, want none", problems(result))
			}
			if len(result.Whole) != 0 {
				t.Error("the loop directive excluded a whole declaration")
			}
			loop, ok := result.Statements[fixture.statement(t, testCase.line)]
			if !ok {
				t.Fatalf("the marked loop is not excluded; excluded statements = %v", result.Statements)
			}
			if loop.Reason != "mandatory traversal" {
				t.Errorf("reason = %q, want the developer's own text", loop.Reason)
			}
			if loop.Function == nil || loop.Function.Name.Name != "Work" {
				t.Error("the loop is not attributed to the function whose body holds it")
			}
			if len(result.Statements) != 1 {
				t.Errorf("statements = %v, want the loop and nothing else", result.Statements)
			}
		})
	}
}

// TestTwoMarkedStatementsOfOneBodyEachKeepTheirExemption covers two distinct direct
// statements of one function each carrying its own directive: both bind, to their
// own statement and for their own reason, and neither is confused for the other by
// the other's position.
func TestTwoMarkedStatementsOfOneBodyEachKeepTheirExemption(t *testing.T) {
	src := "package demo\n\n" +
		"func Work(rows []int) int {\n" +
		"\t//gobigo:skip-check the length is required by the export format\n" +
		"\t_ = len(rows)\n" +
		"\t//gobigo:skip-check the slice is required by the export format\n" +
		"\t_ = rows\n" +
		"\treturn 1\n" +
		"}\n"

	fixture := discover(t, src)
	result := fixture.recognize()
	if len(result.Problems) != 0 {
		t.Fatalf("problems = %v, want none", problems(result))
	}
	if len(result.Statements) != 2 {
		t.Fatalf("statements = %v, want both marked statements", result.Statements)
	}
	for line, want := range map[int]string{5: "the length is required by the export format",
		7: "the slice is required by the export format"} {
		excluded, ok := result.Statements[fixture.statement(t, line)]
		if !ok {
			t.Errorf("the statement on line %d is not excluded", line)
			continue
		}
		if excluded.Reason != want {
			t.Errorf("line %d reason = %q, want %q", line, excluded.Reason, want)
		}
	}
}

// TestGenuineSameLineSiblingsAreAmbiguous covers the refusals that keep a
// statement-scoped directive unambiguous: a direct statement sharing the marked
// statement's opening line, and one that begins on the marked statement's closing
// line. Both leave it unclear which statement the directive excludes, so both are
// reported rather than resolved by guessing.
func TestGenuineSameLineSiblingsAreAmbiguous(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{
			name: "a sibling sharing the opening line",
			src: "package demo\n\n" +
				"func Work(n int) int {\n" +
				"\t//gobigo:skip-check mandatory traversal\n" +
				"\tfor i := 0; i < n; i++ { n-- }; n++\n" +
				"\treturn n\n" +
				"}\n",
		},
		{
			name: "a block statement then a statement",
			src: "package sample\n\nfunc Cost(n int) int {\n" +
				"\t//gobigo:skip-check required work\n" +
				"\t{ n++ }; n++\n" +
				"\treturn n\n" +
				"}\n",
		},
		{
			name: "an empty statement then a statement",
			src: "package sample\n\nfunc Cost(n int) int {\n" +
				"\t//gobigo:skip-check required work\n" +
				"; n++\n" +
				"\treturn n\n" +
				"}\n",
		},
		{
			name: "a statement then an empty block",
			src: "package sample\n\nfunc Cost(n int) int {\n" +
				"\t//gobigo:skip-check required work\n" +
				"\tn++; {}\n" +
				"\treturn n\n" +
				"}\n",
		},
		{
			name: "a sibling on the closing line",
			src: "package demo\n\n" +
				"func Work(n int) int {\n" +
				"\t//gobigo:skip-check mandatory traversal\n" +
				"\tif n > 0 {\n" +
				"\t\tn--\n" +
				"\t}; n++\n" +
				"\treturn n\n" +
				"}\n",
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			result := discover(t, testCase.src).recognize()
			if len(result.Problems) != 1 {
				t.Fatalf("problems = %v, want exactly the ambiguity reported", problems(result))
			}
			if !strings.Contains(result.Problems[0].Message, "ambiguous") {
				t.Errorf("message = %q, want it to report the ambiguity", result.Problems[0].Message)
			}
			if len(result.Statements) != 0 || len(result.Whole) != 0 {
				t.Errorf("an ambiguous directive granted an exclusion: whole=%v statements=%v",
					result.Whole, result.Statements)
			}
		})
	}
}

// TestAWholeAndAStatementDirectiveOfOneDeclarationOverlap covers the one exclusion
// per declaration rule: a doc-group directive and a statement directive of the same
// function state two different exclusions, so the pair is reported as an overlap
// and the statement it names stays assessed.
func TestAWholeAndAStatementDirectiveOfOneDeclarationOverlap(t *testing.T) {
	src := "package demo\n\n" +
		"//gobigo:skip-check whole audit\n" +
		"func Work(n int) int {\n" +
		"\t//gobigo:skip-check mandatory traversal\n" +
		"\tfor i := 0; i < n; i++ {\n" +
		"\t\tn--\n" +
		"\t}\n" +
		"\treturn n\n" +
		"}\n"

	fixture := discover(t, src)
	result := fixture.recognize()
	if len(result.Problems) != 1 {
		t.Fatalf("problems = %v, want exactly the overlap reported", problems(result))
	}
	if !strings.Contains(result.Problems[0].Message, "overlap") {
		t.Errorf("message = %q, want it to report the overlap", result.Problems[0].Message)
	}
	if len(result.Whole) != 1 {
		t.Errorf("whole = %v, want the doc-group exclusion to stand", result.Whole)
	}
	if len(result.Statements) != 0 {
		t.Errorf("statements = %v, want the overlapping statement directive to exclude nothing",
			result.Statements)
	}
}

// TestACarriageReturnInsideTheTokenGrantsNothing covers the spelling the parser does
// not retain: a carriage return inside the token itself is dropped from the
// parser's own comment text, so reading that text would accept a directive the
// developer never spelled. The physical bytes decide, and this comment is not a
// directive and not a directive-shaped attempt either.
func TestACarriageReturnInsideTheTokenGrantsNothing(t *testing.T) {
	src := "package demo\r\n\r\n//gobigo:skip-\rcheck a reason\r\nfunc Bare() int { return 1 }\r\n"
	if result := discover(t, src).recognize(); !result.Empty() {
		t.Errorf("a carriage return inside the token was read as a directive: whole=%v statements=%v problems=%v",
			result.Whole, result.Statements, problems(result))
	}
	// The same file with the token spelled intact on a CRLF line is a directive:
	// only a carriage return that terminates the line is not part of the spelling.
	crlf := "package demo\r\n\r\n//gobigo:skip-check a reason\r\nfunc Bare() int { return 1 }\r\n"
	if result := discover(t, crlf).recognize(); len(result.Whole) != 1 || len(result.Problems) != 0 {
		t.Errorf("a CRLF directive was not recognized: whole=%v problems=%v", result.Whole, problems(result))
	}
}

// TestLookalikesAreNeverDirectives covers every lookalike the grammar must ignore:
// a string, a raw string, a rune literal, ordinary prose, a block comment, and a
// differently spelled marker. None of them is a directive and none is reported.
func TestLookalikesAreNeverDirectives(t *testing.T) {
	src := "package demo\n\n" +
		"// This function describes //gobigo:skip-check nothing at all in prose.\n" +
		"func Lookalikes() string {\n" +
		"\t/*\n" +
		"\t//gobigo:skip-check inside a block comment\n" +
		"\t*/\n" +
		"\ttext := \"//gobigo:skip-check inside a string\"\n" +
		"\traw := `//gobigo:skip-check inside a raw string`\n" +
		"\t_ = text + raw\n" +
		"\tmarker := 'g'\n" +
		"\treturn text + string(marker)\n" +
		"}\n"

	result := discover(t, src).recognize()
	if !result.Empty() {
		t.Errorf("a lookalike was recognized: whole=%v statements=%v problems=%v",
			result.Whole, result.Statements, problems(result))
	}
}

// TestMalformedAttemptsAreReported covers every malformed attempt the grammar
// rejects, each with a physical line and a message that says what to write
// instead.
func TestMalformedAttemptsAreReported(t *testing.T) {
	tests := []struct {
		name string
		src  string
		line int
		want string
	}{
		{
			name: "no reason",
			src:  "package demo\n\n//gobigo:skip-check\nfunc Bare() int { return 1 }\n",
			line: 3, want: "reason",
		},
		{
			name: "blank reason",
			src:  "package demo\n\n//gobigo:skip-check    \nfunc Bare() int { return 1 }\n",
			line: 3, want: "reason",
		},
		{
			name: "space after the slashes",
			src:  "package demo\n\n// gobigo:skip-check a reason\nfunc Bare() int { return 1 }\n",
			line: 3, want: "immediately after //",
		},
		{
			name: "shares its line with code",
			src:  "package demo\n\nfunc Bare() int { return 1 } //gobigo:skip-check a reason\n",
			line: 3, want: "line of its own",
		},
		{
			name: "shares its line with a statement",
			src:  "package demo\n\nfunc Save() int {\n\tsave() //gobigo:skip-check a reason\n\treturn 1\n}\n",
			line: 4, want: "line of its own",
		},
		{
			name: "orphaned above the package clause",
			src:  "//gobigo:skip-check a reason\npackage demo\n",
			line: 1, want: "attached to nothing",
		},
		{
			name: "detached by a blank line",
			src:  "package demo\n\nfunc Save() int {\n\t//gobigo:skip-check a reason\n\n\tsave()\n\treturn 1\n}\n",
			line: 4, want: "attached to nothing",
		},
		{
			name: "detached by an intervening comment",
			src:  "package demo\n\nfunc Save() int {\n\t//gobigo:skip-check a reason\n\t// note\n\tsave()\n\treturn 1\n}\n",
			line: 4, want: "attached to nothing",
		},
		{
			name: "ambiguous above two statements on one line",
			src:  "package demo\n\nfunc Save() int {\n\t//gobigo:skip-check a reason\n\tsave(); done()\n\treturn 1\n}\n",
			line: 4, want: "ambiguous",
		},
		{
			name: "nested inside a closure body",
			src:  "package demo\n\nfunc Run() {\n\tgo func() {\n\t\t//gobigo:skip-check a reason\n\t\tsave()\n\t}()\n}\n",
			line: 5, want: "nested",
		},
		{
			name: "above a bare block",
			src:  "package demo\n\nfunc Save() int {\n\t//gobigo:skip-check a reason\n\t{ }\n\treturn 1\n}\n",
			line: 4, want: "bare block",
		},
		{
			name: "above a struct field",
			src:  "package demo\n\ntype T struct {\n\t//gobigo:skip-check a reason\n\tN int\n}\n",
			line: 4, want: "attached to nothing",
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			result := discover(t, testCase.src).recognize()
			if len(result.Problems) != 1 {
				t.Fatalf("problems = %v, want exactly one", problems(result))
			}
			if result.Problems[0].Line != testCase.line {
				t.Errorf("line = %d, want %d", result.Problems[0].Line, testCase.line)
			}
			if !strings.Contains(result.Problems[0].Message, testCase.want) {
				t.Errorf("message = %q, want it to contain %q", result.Problems[0].Message, testCase.want)
			}
			// A malformed attempt never grants an exclusion of any width.
			if len(result.Whole) != 0 || len(result.Statements) != 0 {
				t.Errorf("a malformed attempt granted an exclusion: whole=%v statements=%v",
					result.Whole, result.Statements)
			}
		})
	}
}

// TestDuplicatesAreReported covers a directive stated twice for the same target,
// at both granularities: neither the first nor the second is silently dropped.
func TestDuplicatesAreReported(t *testing.T) {
	whole := "package demo\n\n" +
		"//gobigo:skip-check a first reason\n" +
		"//gobigo:skip-check a second reason\n" +
		"func Bare() int { return 1 }\n"
	result := discover(t, whole).recognize()
	if len(result.Problems) != 1 {
		t.Fatalf("problems = %v, want the duplicate reported", problems(result))
	}
	if !strings.Contains(result.Problems[0].Message, "already stated") {
		t.Errorf("message = %q, want it to report the duplicate", result.Problems[0].Message)
	}
	if len(result.Whole) != 1 {
		t.Errorf("whole = %v, want the first exclusion to stand", result.Whole)
	}

	// A statement can be claimed only once by construction: the directive that
	// binds it is the one on the line immediately above it, and two directives
	// cannot share that line. Of two stacked directives the lower one is the one
	// adjacent to the statement and binds it, and the upper one is detached and
	// reported, so the pair never reads as one exclusion stated twice.
	stacked := "package demo\n\nfunc Save() int {\n" +
		"\t//gobigo:skip-check a first reason\n" +
		"\t//gobigo:skip-check a second reason\n" +
		"\tsave()\n" +
		"\treturn 1\n}\n"
	fixture := discover(t, stacked)
	result = fixture.recognize()
	if len(result.Problems) != 1 {
		t.Fatalf("problems = %v, want the detached directive reported", problems(result))
	}
	if result.Problems[0].Line != 4 {
		t.Errorf("problem line = %d, want 4, the detached directive's own line", result.Problems[0].Line)
	}
	if _, ok := result.Statements[fixture.statement(t, 6)]; !ok {
		t.Error("the statement adjacent to the lower directive is not excluded")
	}
	if len(result.Whole) != 0 {
		t.Errorf("whole = %v, want no declaration excluded", result.Whole)
	}
}

// TestCaseIsSignificant covers the case-sensitivity of the token: a directive
// spelled differently is not this directive and is not reported.
func TestCaseIsSignificant(t *testing.T) {
	for _, spelling := range []string{
		"//gobigo:Skip-Check a reason",
		"//gobigo:skip-check-A-REASON",
		"//GOBIGO:SKIP-CHECK a reason",
		"//gobigo:skipchecks a reason",
		"//gobigo:skip-checks a reason",
	} {
		src := "package demo\n\n" + spelling + "\nfunc Bare() int { return 1 }\n"
		if result := discover(t, src).recognize(); !result.Empty() {
			t.Errorf("%q was recognized: %v", spelling, problems(result))
		}
	}
	// The exact spelling works, so the refusals are about the spelling and not
	// about the position.
	src := "package demo\n\n//gobigo:skip-check a reason\nfunc Bare() int { return 1 }\n"
	if result := discover(t, src).recognize(); len(result.Whole) != 1 || len(result.Problems) != 0 {
		t.Errorf("the exact spelling was not recognized: whole=%v problems=%v",
			result.Whole, problems(result))
	}
}

// TestValidAcceptsOnlyTheExactDirective covers the predicate the ownership
// grammar uses to tell a valid developer directive from an annotation-like
// comment: only the exact directive with a reason is valid.
func TestValidAcceptsOnlyTheExactDirective(t *testing.T) {
	valid := []string{
		"//gobigo:skip-check a reason",
		"//gobigo:skip-check a reason with a trailing space ",
		"//gobigo:skip-check   a reason with wide spacing",
		"//gobigo:skip-check a reason\r",
		"//gobigo:skip-check reasons with Θ(1) and a tab\there",
	}
	for _, comment := range valid {
		if !exemption.Valid(comment) {
			t.Errorf("Valid(%q) = false, want true", comment)
		}
	}
	invalid := []string{
		"//gobigo:skip-check",
		"//gobigo:skip-check ",
		"//gobigo:skip-check\t",
		"// gobigo:skip-check a reason",
		"/*gobigo:skip-check a reason*/",
		"//gobigo:skip-checks a reason",
		"//gobigo notes",
		"//gobigo:begin",
		"",
	}
	for _, comment := range invalid {
		if exemption.Valid(comment) {
			t.Errorf("Valid(%q) = true, want false", comment)
		}
	}
}

// TestCRLFAndBOMPreserveRecognition covers a directive in a CRLF snapshot and one
// in a snapshot opening with a byte order mark: both are standalone lines and both
// are recognized with the same physical line.
func TestCRLFAndBOMPreserveRecognition(t *testing.T) {
	crlf := "package demo\r\n\r\n//gobigo:skip-check a reason\r\nfunc Bare() int { return 1 }\r\n"
	result := discover(t, crlf).recognize()
	if len(result.Problems) != 0 {
		t.Fatalf("problems = %v, want none for a CRLF snapshot", problems(result))
	}
	if len(result.Whole) != 1 {
		t.Fatalf("whole = %v, want the directive recognized", result.Whole)
	}
	for _, found := range result.Whole {
		if found.Reason != "a reason" {
			t.Errorf("reason = %q, want %q with the carriage return trimmed", found.Reason, "a reason")
		}
		if found.Line != 3 {
			t.Errorf("line = %d, want 3", found.Line)
		}
	}

	bom := "\xef\xbb\xbfpackage demo\n\n\t//gobigo:skip-check a reason\nfunc Bare() int { return 1 }\n"
	if result := discover(t, bom).recognize(); len(result.Problems) != 0 || len(result.Whole) != 1 {
		t.Errorf("a tab-indented directive after a byte order mark: whole=%v problems=%v",
			result.Whole, problems(result))
	}
}

// TestAGenericDeclarationIsExcludedWhole covers a declaration with type
// parameters: recognition reads the syntax the parser retained, so a type
// parameter list neither changes where a directive binds nor stops a directive
// from binding. The analysis reports no bound for such a declaration, which is
// exactly the work an exclusion is for, and the exclusion still states nothing
// about its cost.
func TestAGenericDeclarationIsExcludedWhole(t *testing.T) {
	src := "package demo\n\n" +
		"// First returns its argument.\n" +
		"//gobigo:skip-check the caller fixes the element type at run time\n" +
		"func First[T any](items []T) T {\n" +
		"\treturn items[0]\n" +
		"}\n\n" +
		"type box struct{ value int }\n\n" +
		"func (b box) Pick[T any](other T) T {\n" +
		"\t//gobigo:skip-check the index comes from an external contract\n" +
		"\t_ = b.value\n" +
		"\treturn other\n" +
		"}\n"

	fixture := discover(t, src)
	result := fixture.recognize()
	if len(result.Problems) != 0 {
		t.Fatalf("problems = %v, want none", problems(result))
	}
	first := fixture.declaration(t, "First")
	if len(first.Type.TypeParams.List) != 1 {
		t.Fatalf("First has %d type parameters, want the fixture to be generic", len(first.Type.TypeParams.List))
	}
	if found, ok := result.Whole[first]; !ok {
		t.Error("First is not excluded, want a generic function to be excludable")
	} else if found.Reason != "the caller fixes the element type at run time" {
		t.Errorf("reason = %q, want the developer's own text", found.Reason)
	}

	pick := fixture.declaration(t, "Pick")
	if len(pick.Type.TypeParams.List) != 1 {
		t.Fatalf("Pick has %d type parameters, want the fixture to be generic", len(pick.Type.TypeParams.List))
	}
	// The statement granularity works inside a generic body too, and the body
	// statement is bound by identity rather than by its text. Pick carries no
	// doc-group directive, because a declaration is excluded one way or the other.
	if len(result.Statements) != 1 {
		t.Fatalf("statements = %v, want the one marked statement of Pick", result.Statements)
	}
	for statement, excluded := range result.Statements {
		if excluded.Function != pick {
			t.Errorf("statement %T is attributed to the wrong declaration", statement)
		}
		if excluded.Reason != "the index comes from an external contract" {
			t.Errorf("reason = %q, want the developer's own text", excluded.Reason)
		}
	}
}

// TestTheZeroResultExemptsNothing covers the zero Result: it recognizes nothing,
// so a caller that never ran recognition never grants an exclusion.
func TestTheZeroResultExemptsNothing(t *testing.T) {
	var result exemption.Result
	if !result.Empty() {
		t.Error("the zero Result is not empty")
	}
}
