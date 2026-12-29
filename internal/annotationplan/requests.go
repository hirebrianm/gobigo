package annotationplan

import (
	"fmt"
	"go/ast"
	"go/token"
	"slices"
	"strings"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// This file decides which of a file's analysis results become annotation requests
// at a detail level, and renders each one into the annotation information the
// annotate engine serializes and places.
//
// It holds no rule of its own about cost: every bound, reason, and assumption in a
// request is the analysis's own, carried through unchanged. What happens here is
// target selection and field choice.

// requestsFor maps one report's results onto annotation requests, in discovery
// order and one per target. The level is the caller's resolved one: validation and
// defaulting happen once, upstream, not per request.
//
// Results that are not targets at this level are left out of the requests but stay
// in the report the caller receives, so no finding disappears: an expression result
// describes work inside a statement's token span, where no insertion point exists,
// and a function literal is classified per invocation of the literal.
func requestsFor(report analysis.Report, level Detail, file syntax.File) ([]annotate.Request, []Omission, error) {
	var (
		requests []annotate.Request
		// hosts indexes the requests by target node, which is how an expression
		// result finds the annotation that carries it without a second walk.
		hosts = make(map[*syntax.Node]int, len(report.Results))
		// sources holds the result behind each request, so the educational level can
		// add the reasoning for the target the request describes.
		sources []analysis.Result
		// pairs indexes the four nodes of every proved dependent pair, so a target's
		// counts are read from the node it is rather than rescanned per target.
		pairs = triangularIndex(report)
	)
	for _, result := range report.Results {
		kind, ok := targetKind(result, level)
		if !ok {
			continue
		}
		hosts[result.Target] = len(requests)
		requests = append(requests, annotate.Request{
			Target:     result.Target,
			Annotation: annotationFor(result, kind, pairs[result.Target.Node]),
		})
		sources = append(sources, result)
	}
	var omissions []Omission
	if foldsExpressions(level) {
		omissions = foldExpressions(file, report, requests, hosts, sources, level)
	}
	// Every payload is rendered once here, so a request this function returns is a
	// request the annotate engine can emit. Refusing beats handing back a request
	// whose serialization fails later and gets reported as a placement skip, which
	// would read as a placement problem rather than the payload problem it is.
	for _, request := range requests {
		if _, err := annotate.Serialize(request.Annotation); err != nil {
			return nil, nil, fmt.Errorf("gobigo: %s: the annotation for the target at line %d could not be rendered: %w",
				report.Path, request.Target.Range.Start.Line, err)
		}
	}
	return requests, omissions, nil
}

// target is the annotation form a target's kind requires: a declaration target
// receives the separated summary block the placement rules require of it, and a
// statement target receives a compact line or a block that declares no separator.
type target int

const (
	// targetDecl is a function, method, top-level declaration, or a declaration
	// statement.
	targetDecl target = iota
	// targetStmt is an executable statement.
	targetStmt
)

// targetKind classifies one analysis result as a target at a detail level, and
// reports whether it is one at all.
//
// A function, method, or top-level declaration is a target at every level. Control
// structures are targets from the blocks level up. Every other supported statement
// — a return, an assignment, a call, an increment, a local declaration statement —
// is a target at the statements level, which is the default. The two wider levels
// add no target: they carry the same target set and put more inside each target's
// one annotation.
//
// Three result kinds are never targets. An expression result describes work inside
// a statement's token span, where no insertion point exists (specification section
// 5.5), so it is never requested on its own; the levels that carry expression detail
// fold it into the enclosing target instead. A function literal is classified per
// invocation of the literal and is not a declaration the placement rules accept as a
// target. An import is resolved by the compiler and must never receive an annotation
// that would separate it from a cgo preamble.
//
// What is *not* decided here is whether a target can be placed. A statement the
// placement rules decline — one inside a control header, one sharing a line with
// another statement, a labeled statement — is still requested, so its skip is
// reported with the planner's own reason instead of being suppressed here.
func targetKind(result analysis.Result, level Detail) (target, bool) {
	switch node := result.Target.Node.(type) {
	case *ast.FuncDecl:
		return targetDecl, true
	case *ast.GenDecl:
		// Only a top-level declaration reaches here: the analysis reports one inside
		// a body as the declaration statement that wraps it.
		if node.Tok == token.IMPORT {
			return targetStmt, false
		}
		return targetDecl, true
	case *ast.DeclStmt:
		// A declaration statement is a statement target — the blocks level covers
		// control structures only — but it renders as the separated block a
		// declaration receives, because the placement rules require that of it.
		if level.width() < widthStatements {
			return targetStmt, false
		}
		return targetDecl, true
	case *ast.ForStmt, *ast.RangeStmt, *ast.IfStmt,
		*ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
		if level.width() < widthBlocks {
			return targetStmt, false
		}
		return targetStmt, true
	case *ast.AssignStmt, *ast.IncDecStmt, *ast.ReturnStmt, *ast.ExprStmt,
		*ast.LabeledStmt, *ast.GoStmt, *ast.DeferStmt, *ast.SendStmt, *ast.BranchStmt:
		if level.width() < widthStatements {
			return targetStmt, false
		}
		return targetStmt, true
	default:
		// Expressions, function literals, and anything else the placement rules do
		// not accept as a target.
		return targetStmt, false
	}
}

// foldsExpressions reports whether a level carries expression detail folded into the
// annotation of the target that encloses it.
func foldsExpressions(level Detail) bool { return level.width() >= widthExpressions }

// annotationFor renders one result into the annotation information for its target.
//
// The form follows the content, not the level. A declaration target is always a
// block closed by a separator, because a compact annotation is never used at a
// declaration (rule P12).
//
// A statement is compact when its content fits on one line, which is the everyday
// form and the quietest one. It becomes a block in the two cases where compact
// cannot carry the content honestly:
//
//   - A conditional bound. The assumptions a conditional bound depends on are a
//     block-only field, and dropping them to save lines would report a precondition
//     the bound rests on as though it were settled. The assumptions travel with
//     every unit that carries one.
//   - A value too long for one line. The analysis's explanation of an unknown is a
//     full sentence, and the compact form has no continuation line to wrap it into.
//     A block wraps it under the serializer's own column budget instead of
//     truncating the explanation or running past the width every other generated
//     line respects.
//   - A bound that grows with an input size. The `Input size` field names that size
//     and is a block-only field, so a Θ(1 + n) or a Θ(1 + log₂ N) target carries the
//     definition beside its bound rather than a letter a reader has no way to resolve.
//   - A recognized halving loop. The loop's own annotation carries the two exact counts
//     the analysis established for it, `Iterations` for its body and `Evaluations` for
//     its condition, both scoped `per execution`, beside the size the value at loop
//     entry is stated in and its proved bound.
//   - Cumulative work over one entry into an enclosing proved loop. A direct
//     statement of a proved range body, the direct body statements of a proved
//     halving loop, and the single body statement of a proved integer traversal carry
//     the size their loop is stated in, their own `Time`, and the `Cumulative time`
//     and `Executions` the analysis established for them over that one entry. The
//     size field is block-only and names the entry the work is counted over, and no
//     physical line number appears in any of it. A proved halving loop's condition
//     carries none of it: that is an expression and not a target, and the loop already
//     reports its `Evaluations`.
//   - The outer loop, inner loop, condition and guarded increment of a
//     triangular traversal each get their own counts and a shared size
//     definition and assumption. The counts leave each time bound intact.
//   - A recognized search reports best and worst times over one size. Only
//     searches that read the built-in len need an Assumptions field.
//   - A counted statement of a proved first-match scan. The loop, its comparison,
//     the optional bare continue and the match return each carry the conditional
//     counts the scan proved for them over one entry into the loop, beside the size
//     taken at loop entry and the shared len assumption, so the annotation is a block.
//   - One justified amortized average. The inner loop of the carry-counting shape
//     states `Time (amortized)` beside the `Time` that stays unknown, and names in
//     `Assumptions` the sequence that average is taken over, because an average over
//     no stated sequence is an average over nothing. `Assumptions` is block-only, so
//     the annotation is a block.
//
// Declaration summaries place storage after time and frequency. When
// time is unknown, conditional storage supplies the size and assumptions.
//
// An unknown bound states the analysis's explanation inside its value, which is how
// specification section 2.3 renders it, rather than leaving a bare unknown that says
// nothing about why. A supported bound's explanation restates the rule that produced
// it and is left to the report: repeating it on every annotated statement is
// boilerplate, and the finding is not lost by leaving it there.
func annotationFor(result analysis.Result, kind target, counts *triangularCounts) annotate.Annotation {
	bound := result.Time
	conditional := bound.Certainty == analysis.CertaintyConditional
	// growing reports that the bound carries a typed input size the annotation must
	// name. It is read from the bound's own fields and never from its expression, so
	// a bound that merely renders like a growing one gains no size field. Five growth
	// classes carry one, and the nested and sequential ones carry two.
	growing := bound.Dimension.Symbol != "" && bound.Dimension.Definition != "" &&
		(bound.Growth == analysis.GrowthLinear || bound.Growth == analysis.GrowthLogarithmic ||
			bound.Growth == analysis.GrowthNestedRanges || bound.Growth == analysis.GrowthTriangular ||
			bound.Growth == analysis.GrowthSequentialRanges)
	// halving is the pair of exact counts of the recognized loop this result reports,
	// which is present only on that loop's own statement.
	halving := result.Halving
	// pair is the exact counts of one proved pair of indexed loops, present only on the
	// outer loop's own statement, and conditional like the bound beside them.
	pair := result.Indexed
	// cases is the pair of time cases of one recognized scan, selected by the
	// analysis's own gate, present only on that declaration's own result, and each case a
	// bound of one case rather than the cost of the declaration.
	cases := result.Cases()
	// amortized is the one justified average per operation of one named sequence,
	// selected by the analysis's own gate, present only on the inner loop it describes,
	// and never a bound of that loop's own execution.
	amortized := result.AmortizedMeasure()
	// cumulative is the work one operation of a proved loop performs over a single
	// entry into it. Its own size is the enclosing loop's, not the operation's Θ(1)
	// bound's, which carries none.
	cumulative := cumulativeWork(result)
	// work is the conditional statement counts of one proved first-match indexed
	// scan, present only on the loop, its single comparison, the optional bare
	// continue and the match return inside it. The counts qualify the declaration's
	// two cases, state no cost of their own and never replace the target's bound.
	work := result.FirstMatchWork()
	// space is the validated storage record for this declaration, if any, and
	// conditionalSpace supplies the shared dimensions and assumptions.
	space, conditionalSpace := declarationSpace(result)

	annotation := annotate.Annotation{Block: kind == targetDecl || conditional || growing || cumulative != nil ||
		halving != nil || counts != nil || cases != nil || amortized != nil || work != nil}
	if label, name := symbolLabel(result); label != "" {
		annotation.Fields = append(annotation.Fields, annotate.Field{Label: label, Value: name})
	}
	switch {
	case work != nil:
		// The scan's statements state the declaration's own size, taken at loop
		// entry the way every other count of the shape is dated.
		annotation.Fields = append(annotation.Fields,
			annotate.Field{Label: "Input size", Value: work.Size.Definition + " at loop entry"})
	case halving != nil:
		// The size a halving count is stated in is the value the loop's integer
		// parameter held when it was entered, clamped from below at one, so the field
		// says when it was taken: at loop entry, not at the invocation.
		annotation.Fields = append(annotation.Fields,
			annotate.Field{Label: "Input size", Value: halving.Dimension.Definition + " at loop entry"})
	case growing:
		annotation.Fields = append(annotation.Fields,
			annotate.Field{Label: "Input size", Value: growingSize(result, kind)})
	case counts != nil:
		// The pair's own size, in the definition the fact states it by. The outer loop
		// takes the branch above, because a proved triangular bound is a growing one and
		// already names this same definition.
		annotation.Fields = append(annotation.Fields,
			annotate.Field{Label: "Input size", Value: counts.size})
	case cases != nil:
		// The one size both cases are stated in, in the definition the record states it
		// by. The declaration's own bound names no size, because it asserts nothing.
		annotation.Fields = append(annotation.Fields,
			annotate.Field{Label: "Input size", Value: cases.Size.Definition})
	case cumulative != nil:
		annotation.Fields = append(annotation.Fields,
			annotate.Field{Label: "Input size", Value: cumulativeSize(cumulative)})
	case conditionalSpace != nil:
		// Use the storage proof's definitions in parameter order.
		size := conditionalSpace.Dimension.Definition
		if conditionalSpace.InnerDimension.Definition != "" {
			size += " and " + conditionalSpace.InnerDimension.Definition
		}
		annotation.Fields = append(annotation.Fields,
			annotate.Field{Label: "Input size", Value: size})
	}
	if cases != nil {
		// A scan has two costs and no single one, so the block states the two cases and
		// no unqualified `Time`. Neither case covers the other, and the unknown bound
		// beside them is not a third claim about either.
		annotation.Fields = append(annotation.Fields,
			annotate.Field{Label: "Time (best)", Value: caseValue(cases.Best, cases)},
			annotate.Field{Label: "Time (worst)", Value: caseValue(cases.Worst, cases)})
	} else {
		annotation.Fields = append(annotation.Fields,
			annotate.Field{Label: "Time", Value: boundValue(result, counts)})
	}
	if amortized != nil {
		// The average beside the unknown. The two answer different questions: `Time` is
		// the cost of one execution of this loop, which the analysis states nothing
		// about, and this is the average work per operation over the sequence the
		// record names in `Assumptions` below.
		annotation.Fields = append(annotation.Fields,
			annotate.Field{Label: "Time (amortized)",
				Value: measureValue(analysis.Bound{
					Kind:       amortized.Kind,
					Expression: amortized.Expression,
					Certainty:  amortized.Certainty,
				})})
	}
	if work != nil {
		// The counts this statement carries over one entry into the scan's loop,
		// which for this shape is one invocation of the declaration. Each count is
		// a conditional frequency the data decides rather than a bound, and the
		// mandatory scope qualifier closes it; the cumulative figure is an upper
		// bound over the same entry and never a budget input. Only the record's
		// relevant nonempty figures are inserted, in the canonical order.
		if work.CumulativeTime != "" {
			annotation.Fields = append(annotation.Fields,
				annotate.Field{Label: "Cumulative time", Value: work.CumulativeTime + " (conditional)"})
		}
		if work.Iterations != "" {
			annotation.Fields = append(annotation.Fields,
				annotate.Field{Label: "Iterations", Value: work.Iterations + " (per execution)"})
		}
		if work.Evaluations != "" {
			annotation.Fields = append(annotation.Fields,
				annotate.Field{Label: "Evaluations", Value: work.Evaluations + " (per execution)"})
		}
		if work.Executions != "" {
			annotation.Fields = append(annotation.Fields,
				annotate.Field{Label: "Executions", Value: work.Executions + " (per execution)"})
		}
	}
	if halving != nil {
		// The two exact counts of this very loop, each scoped to one entry into it and
		// each a frequency rather than a bound. Only the loop's own annotation carries
		// them: an enclosing declaration's block states the target's own bound and no
		// count of a statement inside it.
		annotation.Fields = append(annotation.Fields,
			annotate.Field{Label: "Iterations", Value: halving.Body + " (per execution)"},
			annotate.Field{Label: "Evaluations", Value: halving.Guards + " (per execution)"})
	}
	if pair != nil {
		// The inner counts and body total appear in explain.
		annotation.Fields = append(annotation.Fields,
			annotate.Field{Label: "Iterations", Value: pair.OuterIterations + " (per execution)"},
			annotate.Field{Label: "Evaluations", Value: pair.OuterEvaluations + " (per execution)"})
	}
	if counts != nil {
		// The counts this very target states, taken from the fact verbatim and never
		// composed into a cost. A `total` figure covers one entire traversal of the outer
		// loop, and a `per execution` figure covers one entry into it.
		annotation.Fields = append(annotation.Fields, counts.fields...)
	}
	if growing && isRange(result.Target.Node) && countedRange(result) &&
		(bound.Growth == analysis.GrowthLinear || bound.Growth == analysis.GrowthNestedRanges) {
		// Only a range the rules actually counted states a body count, and only the
		// inner range counts iterations per outer iteration.
		annotation.Fields = append(annotation.Fields,
			annotate.Field{Label: "Iterations", Value: iterationCount(result)})
	}
	if cumulative != nil {
		// The operation's own per-execution bound stays in `Time` above and is not
		// restated here: what these two add is the exact count over one entry into the
		// enclosing loop and the total that count produces. The scope qualifier on
		// `Executions` says which entry that is, as section 3.7 defines it: a single
		// loop's body count is `per execution`, and a nested pair's product is `total`
		// over one execution of the pair.
		annotation.Fields = append(annotation.Fields,
			annotate.Field{Label: "Cumulative time",
				Value: cumulative.Kind.String() + "(" + cumulative.Expression + ")"},
			annotate.Field{Label: cumulativeCountLabel(cumulative),
				Value: cumulative.Count + " (" + cumulativeCountScope(cumulative) + ")"})
	}
	if fields := spaceFields(space); len(fields) > 0 {
		annotation.Fields = append(annotation.Fields, fields...)
	}
	switch {
	case work != nil:
		// The one precondition the scan's counts share, restated once per counted
		// target and never duplicated beside a bound that rests on the same one.
		annotation.Fields = append(annotation.Fields,
			annotate.Field{Label: "Assumptions", Value: join(work.Assumptions)})
	case conditional:
		annotation.Fields = append(annotation.Fields,
			annotate.Field{Label: "Assumptions", Value: join(bound.Assumptions)})
	case counts != nil:
		// The one precondition the counts rest on, named in full because the target's
		// own bound states none. The outer loop takes the branch above, where its proved
		// conditional bound already carries the very same one.
		annotation.Fields = append(annotation.Fields,
			annotate.Field{Label: "Assumptions", Value: join(counts.assumptions)})
	case cases != nil && len(cases.Assumptions) > 0:
		// The cases share the same precondition when they depend on len.
		annotation.Fields = append(annotation.Fields,
			annotate.Field{Label: "Assumptions", Value: join(cases.Assumptions)})
	case conditionalSpace != nil:
		// All conditional storage measures share these assumptions.
		annotation.Fields = append(annotation.Fields,
			annotate.Field{Label: "Assumptions", Value: join(conditionalSpace.Assumptions)})
	case amortized != nil:
		// The sequence the average is taken over, and the parameter range that
		// sequence holds. It is named here because the `Time` above states nothing and
		// the field below would otherwise read as a per-execution constant.
		annotation.Fields = append(annotation.Fields,
			annotate.Field{Label: "Assumptions", Value: join(amortized.Assumptions)})
	}
	if !annotation.Block && !fitsCompact(annotation) {
		annotation.Block = true
	}
	// A separator belongs to a declaration summary alone: it is what keeps the block
	// from becoming the declaration's documentation. A statement block owns no
	// separator (rule P12).
	annotation.Separator = kind == targetDecl
	return annotation
}

// Only conditional cases need a certainty qualifier.
func caseValue(c analysis.SearchCase, cases *analysis.SearchCases) string {
	value := c.Kind.String() + "(" + c.Expression + ")"
	if cases.Certainty == analysis.CertaintyConditional {
		return value + " (" + cases.Certainty.String() + ")"
	}
	return value
}

// A linear time bound alone supplies no iteration count. The outer
// count of a nested pair lives on the pair rather than on Trips.
func countedRange(result analysis.Result) bool {
	return result.Trips != nil || result.NestedRanges != nil
}

// iterationCount preserves the scope of the range being annotated.
func iterationCount(result analysis.Result) string {
	count := result.Time.Dimension.Symbol + " (per execution)"
	if innerScoped(result) {
		count = result.Trips.Dimension.Symbol + " (" + analysis.NestedInnerScope + ")"
	}
	return count
}

// innerScoped reports whether the pair supplied this inner range's count.
func innerScoped(result analysis.Result) bool {
	return result.Trips != nil && result.Trips.Scope == analysis.NestedInnerScope
}

// cumulativeWork selects supported body statements. The guard is an
// expression, so its count appears on the loop under Evaluations.
func cumulativeWork(result analysis.Result) *analysis.Cumulative {
	cumulative := result.Cumulative
	if cumulative == nil {
		return nil
	}
	switch cumulative.Over {
	case analysis.CumulativeRange, analysis.CumulativeHalving, analysis.CumulativeNested,
		analysis.CumulativeConditional, analysis.CumulativeInteger:
		return cumulative
	}
	return nil
}

// growingSize dates the two lengths of a two-size bound at the scope that applies to
// that target. A nested pair is read at outer range entry, because that is the point
// where both of its lengths hold, and its inner loop needs only the second size. A
// sequential declaration sums two traversals over two parameters, so both lengths are
// invocation inputs of the declaration itself and carry no entry qualifier at all.
func growingSize(result analysis.Result, kind target) string {
	bound := result.Time
	if !pairSize(bound) {
		if innerScoped(result) {
			return bound.Dimension.Definition + " at outer range entry"
		}
		return bound.Dimension.Definition
	}
	sizes := bound.Dimension.Definition + " and " + bound.InnerDimension.Definition
	if kind == targetDecl || bound.Growth == analysis.GrowthSequentialRanges {
		return sizes
	}
	if result.Indexed != nil {
		return sizes + " at outer loop entry"
	}
	return sizes + " at outer range entry"
}

// pairSize reports whether one bound states two independent lengths, which only the
// nested product and the sequential sum do. It is read from the typed growth class
// and the two definitions, never from the expression.
func pairSize(bound analysis.Bound) bool {
	if bound.InnerDimension.Definition == "" {
		return false
	}
	return bound.Growth == analysis.GrowthNestedRanges || bound.Growth == analysis.GrowthSequentialRanges
}

// cumulativeSize records when the enclosing loop measured its input. A nested pair's
// work is stated in both of its sizes, dated at outer range entry where both hold. A
// proved integer traversal dates its size at loop entry however its loop is written:
// an integer range takes the parameter's clamped value at loop entry exactly as a
// counted for does, so only the slice range's default branch keeps the range-entry
// wording.
func cumulativeSize(cumulative *analysis.Cumulative) string {
	switch cumulative.Over {
	case analysis.CumulativeHalving, analysis.CumulativeInteger:
		return cumulative.Dimension.Definition + " at loop entry"
	case analysis.CumulativeNested:
		return cumulative.Dimension.Definition + " and " + cumulative.InnerDimension.Definition +
			" at outer range entry"
	default:
		return cumulative.Dimension.Definition + " at range entry"
	}
}

// cumulativeCountLabel names the field a cumulative count belongs under. A conditional
// block's count is the number of times its condition was evaluated, which the vocabulary
// keeps under `Evaluations`, and every other record counts the executions of the
// operation it belongs to, which the vocabulary keeps under `Executions`. The record's
// own kind says which, so no rendered figure is read to decide.
func cumulativeCountLabel(cumulative *analysis.Cumulative) string {
	if cumulative.Over == analysis.CumulativeConditional {
		return "Evaluations"
	}
	return "Executions"
}

// cumulativeCountScope states the scope qualifier an Executions field carries. A
// nested pair's count is the product over one entry into the outer range, so it is
// scoped to the total for that one execution of the pair, while a single loop's body
// count is scoped per execution of that loop.
func cumulativeCountScope(cumulative *analysis.Cumulative) string {
	if cumulative.Over == analysis.CumulativeNested {
		return "total"
	}
	return "per execution"
}

// isRange identifies a range statement for its Iterations field.
//
// The question is asked of the syntax node the analysis reported, not of a label or a
// rendered bound, so a statement that merely sits beside a loop is not counted with
// it.
func isRange(node any) bool {
	_, ok := node.(*ast.RangeStmt)
	return ok
}

// fitsCompact reports whether an annotation's content is short enough for the
// compact form, judged by the serializer rather than by a width restated here.
//
// The question is asked of the block rendering of the same fields: a block emits one
// line per field unless the serializer had to wrap a value into owned continuation
// lines, so a block longer than its fields means the content overflowed the column
// budget. That is the serializer's own budget, read from its own output, so the two
// forms can never disagree about what fits and no second constant can drift from the
// first.
//
// The block form's field lines carry a one-character-longer marker than the compact
// line does, so the judgement is conservative by a column or two: content that just
// barely fits is rendered as a block, which is always safe.
//
// The check is a measurement, not a validation. An annotation that does not fit is
// still valid, and the caller renders it as a block, where the serializer wraps the
// value and nothing is lost.
func fitsCompact(annotation annotate.Annotation) bool {
	block := annotation
	block.Block = true
	lines, err := annotate.Serialize(block)
	if err != nil {
		// An annotation the serializer refuses is not one this package can choose a
		// form for; requestsFor reports the refusal.
		return true
	}
	// One begin line, one line per unwrapped field, and one end line.
	return len(lines) == len(annotation.Fields)+2
}

// symbolLabel names the declaration an annotation describes, as the block's symbol
// field. A method is named as a method and a function as a function; the two labels
// are alternatives for one role, so an annotation carries one of them and never
// both.
//
// A declaration with no single name — a var, const, or type declaration, or a
// declaration statement — carries no symbol field. Naming its first spec would name
// one of several things the declaration declares, and a name the analysis did not
// report is a name this package would be inventing.
func symbolLabel(result analysis.Result) (label, name string) {
	funcDecl, ok := result.Target.Node.(*ast.FuncDecl)
	if !ok {
		return "", ""
	}
	if funcDecl.Recv != nil && len(funcDecl.Recv.List) > 0 {
		return "Method", funcDecl.Name.Name
	}
	return "Function", funcDecl.Name.Name
}

// boundValue renders a bound the way specification section 2.3 reads it: the
// notation and its expression, the certainty tag when the bound is not
// established, and — for a bound that asserts nothing — the analysis's explanation
// in place of an expression, as `unknown (reason)`.
//
// The kind and expression come from the analysis verbatim. An unknown bound
// therefore renders as an explicit unknown carrying its reason rather than as an
// empty value the grammar would refuse, and never as a constant. `counts` is non-nil
// only for one of the four targets of a proved dependent pair, which is the one case
// where the analysis's own reason has to give way.
func boundValue(result analysis.Result, counts *triangularCounts) string {
	bound := result.Time
	if !bound.Supported() {
		return bound.Kind.String() + " (" + orNoReason(result, counts) + ")"
	}
	return measureValue(bound)
}

// measureValue renders a supported bound as its notation, its expression, and the
// certainty tag when the bound is not established. The time bound and each storage
// measure come through here, so both are read from their own typed bound.
func measureValue(bound analysis.Bound) string {
	value := bound.Kind.String() + "(" + bound.Expression + ")"
	if bound.Certainty == analysis.CertaintyConditional {
		return value + " (" + bound.Certainty.String() + ")"
	}
	return value
}

// declarationSpace selects validated storage and any shared conditions.
//
// A conditional storage measure supplies the annotation's size and assumptions
// when the declaration's own time bound asserts nothing. Where the declaration
// also carries a supported time bound, the record is kept only when that bound
// states this very size and rests on these very conditions: the two claims then
// agree, so the annotation states each of them once, from the bound, and the
// storage fields add no duplicate. A bound that states anything else conflicts
// with the record, so only the storage fields are withheld and the bound still
// renders, which is what a supported time bound beside a conditional measure
// meant before one rule proved both.
//
// Stack space shares the size stated by the declaration's time bound.
func declarationSpace(result analysis.Result) (*analysis.Space, *analysis.Bound) {
	if result.Kind != analysis.TargetFunction {
		return nil, nil
	}
	space := result.Space
	if space == nil || !space.Supported() {
		return nil, nil
	}
	if space.Stack != nil && !analysis.StackTimeMatches(result.Time, space.Stack.Dimension) {
		return nil, nil
	}
	measure := space.ConditionalMeasure()
	if measure != nil && result.Time.Supported() && !sharesClaim(*measure, result.Time) {
		return nil, nil
	}
	return space, measure
}

// sharesClaim reports whether a supported time bound states exactly one size —
// the very size one conditional storage measure is stated in, and no second size
// of its own — and rests on the very conditions it lists, so the annotation can
// render either of them once. A bound carrying a second size states a size the
// storage fields would have to render too, which is a conflict and not a
// duplicate.
func sharesClaim(measure analysis.Bound, bound analysis.Bound) bool {
	empty := analysis.Dimension{}
	if bound.Certainty != analysis.CertaintyConditional || bound.InnerDimension != empty ||
		measure.InnerDimension != empty || measure.Dimension != bound.Dimension {
		return false
	}
	return slices.Equal(measure.Assumptions, bound.Assumptions)
}

// spaceFields renders the validated record in the canonical field order.
func spaceFields(space *analysis.Space) []annotate.Field {
	if space == nil {
		return nil
	}
	fields := []annotate.Field{
		{Label: "Additional space", Value: measureValue(space.Additional)},
		{Label: "Output space", Value: measureValue(space.Output)},
	}
	if space.Total != nil {
		fields = append(fields, annotate.Field{Label: "Total space", Value: measureValue(*space.Total)})
	}
	if space.Stack != nil {
		fields = append(fields, annotate.Field{Label: "Stack space", Value: measureValue(*space.Stack)})
	}
	if space.CumulativeAllocation != nil {
		fields = append(fields, annotate.Field{Label: "Cumulative allocation", Value: measureValue(*space.CumulativeAllocation)})
	}
	return fields
}

// join renders a list as one field value. A field value is a single line, so the
// items are joined with a separator the grammar carries and keep their own order:
// reordering or dropping an assumption would change what the bound depends on.
//
// The list is never empty when this is called — a conditional bound always lists
// what it is conditional on — so the fallback names the absence rather than
// emitting an empty payload.
func join(items []string) string {
	if len(items) == 0 {
		return "no assumption is stated"
	}
	return strings.Join(items, "; ")
}

// orNoReason is the explanation an unknown result carries, with a fallback for a
// result that reports none, so a rendered payload is never empty.
//
// A target one of the proved pair's counts belongs to states the accurate one instead.
// The generic diagnostic a loop and a branch report both deny that any count exists, and
// the block states those very counts beside it.
func orNoReason(result analysis.Result, counts *triangularCounts) string {
	if counts != nil {
		return triangularReason
	}
	if result.Reason != "" {
		return result.Reason
	}
	return "the analysis states no explanation for this result"
}
