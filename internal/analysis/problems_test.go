package analysis

import (
	"go/ast"
	"slices"
	"testing"

	"github.com/hirebrianm/gobigo/internal/syntax"
)

func problemPosition(offset int) syntax.Position {
	return syntax.Position{Offset: offset, Line: 1, Column: offset + 1}
}

func nodeSpan(start, end int) *syntax.Node {
	return &syntax.Node{Range: syntax.Range{Start: problemPosition(start), End: problemPosition(end)}}
}

// The type checker may report errors out of source order. Searching must
// preserve that order and use half-open byte ranges for both kinds of lookup.
func TestProblemContainment(t *testing.T) {
	problems := []problem{newProblem(problemPosition(30)), newProblem(problemPosition(10)),
		newProblem(problemPosition(20)), newProblem(problemPosition(20))}
	before := slices.Clone(problems)
	a := newAnalyzer(syntax.File{}, evidence{illTyped: true, problems: problems}, nil, nil, nil, nil, newWordChain(), newTableChain(), newWrapperChain())
	decl := &ast.FuncDecl{}
	for _, tc := range []struct {
		start, end int
		want       bool
	}{
		{0, 10, false}, {10, 11, true}, {11, 20, false}, {20, 30, true}, {20, 20, false},
		{19, 21, true}, {21, 30, false}, {30, 31, true}, {31, 50, false}, {0, 50, true},
		{32, 31, true}, // Invalid ranges cannot rule out a problem.
	} {
		node := nodeSpan(tc.start, tc.end)
		a.nodes[decl] = node
		if a.unsound(node) != tc.want || a.declarationHasProblems(decl) != tc.want {
			t.Errorf("range [%d,%d), want problem = %t", tc.start, tc.end, tc.want)
		}
	}
	report := a.report(syntax.File{})
	if !slices.Equal(problems, before) || len(report.TypeErrors) != len(before) {
		t.Fatal("index construction changed the diagnostic list")
	}
	for i, found := range before {
		if got, want := report.TypeErrors[i], formatProblem(found); got != want {
			t.Errorf("TypeErrors[%d] = %q, want %q", i, got, want)
		}
	}
}

func TestProblemScope(t *testing.T) {
	located := newProblem(problemPosition(30))
	for _, tc := range []struct {
		name                     string
		ev                       evidence
		missing, inside, outside bool
	}{
		{"clean", evidence{}, false, false, false},
		{"inactive", evidence{problems: []problem{located}}, false, false, false},
		{"empty", evidence{illTyped: true}, false, false, false},
		{"located", evidence{illTyped: true, problems: []problem{located}}, true, true, false},
		{"unlocated", evidence{illTyped: true, problems: []problem{located, newProblem(syntax.Position{})}}, true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAnalyzer(syntax.File{}, tc.ev, nil, nil, nil, nil, newWordChain(), newTableChain(), newWrapperChain())
			if a.declarationHasProblems(&ast.FuncDecl{}) != tc.missing || a.unsound(&syntax.Node{}) != tc.missing ||
				a.unsound(nodeSpan(20, 40)) != tc.inside || a.unsound(nodeSpan(50, 60)) != tc.outside {
				t.Errorf("incorrect diagnostic scope for %+v", tc.ev.problems)
			}
		})
	}
}

func TestProblemIndexPerFile(t *testing.T) {
	build := func(offset int) *analyzer {
		ev := evidence{illTyped: true, problems: []problem{newProblem(problemPosition(offset))}}
		return newAnalyzer(syntax.File{}, ev, nil, nil, nil, nil, newWordChain(), newTableChain(), newWrapperChain())
	}
	first, second := build(20), build(70)
	left, right := nodeSpan(10, 30), nodeSpan(60, 80)
	if !first.unsound(left) || first.unsound(right) || second.unsound(left) || !second.unsound(right) {
		t.Error("type errors leaked between files")
	}
}

func TestProblemIndexCleanAllocations(t *testing.T) {
	for _, ev := range []evidence{{}, {illTyped: true}} {
		if got := testing.AllocsPerRun(50, func() { indexProblems(ev) }); got != 0 {
			t.Errorf("clean index allocated %v times, want zero", got)
		}
	}
}
