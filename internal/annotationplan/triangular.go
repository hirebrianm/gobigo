package annotationplan

import (
	"go/ast"
	"strings"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/annotate"
)

// A known count can coexist with an unknown inclusive time.
const triangularReason = "the counts of this target are known under an assumption, " +
	"but its inclusive time is not"

// triangularCounts holds the scoped fields for one statement.
type triangularCounts struct {
	size        string
	assumptions []string
	fields      []annotate.Field
}

// triangularTarget is one of the pair's four nodes beside the counts it states.
type triangularTarget struct {
	node   ast.Node
	fields []annotate.Field
}

// triangularIndex assigns counts by syntax node. Each verified pair
// occupies its own declaration, so the four statements are disjoint.
func triangularIndex(report analysis.Report) map[ast.Node]*triangularCounts {
	index := make(map[ast.Node]*triangularCounts)
	for _, result := range report.Results {
		outer, ok := result.Target.Node.(*ast.ForStmt)
		if !ok || !completeFact(result.Triangular) {
			continue
		}
		if _, taken := index[outer]; taken {
			continue
		}
		targets, ok := triangularTargets(result.Triangular, outer)
		if !ok {
			continue
		}
		for _, target := range targets {
			index[target.node] = &triangularCounts{
				size:        result.Triangular.Size.Definition,
				assumptions: result.Triangular.Assumptions,
				fields:      target.fields,
			}
		}
	}
	return index
}

// triangularTargets recovers the pair's other three nodes from the outer statement its
// fact belongs to, and states what each of the four describes. The shape proof already
// established this structure, so the walk only recovers node identity from it.
func triangularTargets(fact *analysis.Triangular, outer *ast.ForStmt) ([]triangularTarget, bool) {
	inner, ok := soleStatement(outer.Body).(*ast.ForStmt)
	if !ok {
		return nil, false
	}
	guarded, ok := soleStatement(inner.Body).(*ast.IfStmt)
	if !ok {
		return nil, false
	}
	increment, ok := soleStatement(guarded.Body).(*ast.IncDecStmt)
	if !ok {
		return nil, false
	}
	return []triangularTarget{
		{node: outer, fields: []annotate.Field{
			{Label: "Iterations", Value: fact.OuterIterations + " (per execution)"},
			{Label: "Evaluations", Value: fact.OuterEvaluations + " (per execution)"}},
		},
		{node: inner, fields: []annotate.Field{
			{Label: "Iterations", Value: fact.PairIterations + " (total)"},
			{Label: "Evaluations", Value: fact.PairEvaluations + " (total)"}},
		},
		{node: guarded, fields: []annotate.Field{
			{Label: "Evaluations", Value: fact.PairIterations + " (total)"}},
		},
		{node: increment, fields: []annotate.Field{
			{Label: "Executions",
				Value: fact.IncrementLower + " to " + fact.IncrementUpper + " (total)"}},
		},
	}, true
}

// soleStatement returns the one statement a body holds, or none at all.
func soleStatement(body *ast.BlockStmt) ast.Stmt {
	if body == nil || len(body.List) != 1 {
		return nil
	}
	return body.List[0]
}

// completeFact checks the fields needed to render the conditional counts.
func completeFact(fact *analysis.Triangular) bool {
	if fact == nil || fact.Certainty != analysis.CertaintyConditional {
		return false
	}
	if strings.TrimSpace(fact.Size.Symbol) == "" || strings.TrimSpace(fact.Size.Definition) == "" {
		return false
	}
	for _, figure := range []string{fact.OuterIterations, fact.OuterEvaluations, fact.PairIterations,
		fact.PairEvaluations, fact.IncrementLower, fact.IncrementUpper} {
		if strings.TrimSpace(figure) == "" {
			return false
		}
	}
	return namedClauses(fact.Assumptions) && namedClauses(fact.Evidence)
}

// namedClauses reports whether every clause is present and non-blank.
func namedClauses(texts []string) bool {
	if len(texts) == 0 {
		return false
	}
	for _, text := range texts {
		if strings.TrimSpace(text) == "" {
			return false
		}
	}
	return true
}
