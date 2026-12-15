package annotationplan

import (
	"fmt"
	"go/ast"
	"strings"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// This file folds expression results into the annotation of the target that
// encloses them, at the two detail levels that carry expression detail.
//
// It adds no cost of its own and holds no payload rule: every bound, assumption,
// and explanation is the analysis's, the excerpt is the snapshot's own bytes, and
// what the grammar can carry is decided by the annotate serializer. What happens
// here is finding the host, splitting an excerpt into the lines the grammar takes,
// and reporting honestly what could not be carried.

// maxSubexpressions is the per-target budget: how many expression results one
// annotation carries as subexpression groups.
//
// The budget bounds the size of one generated block. A deeply nested expression is
// one result per level, so without a limit a single statement could carry hundreds
// of groups and produce an annotation far larger than the code it describes. An
// expression past the budget is not dropped: it is reported as an omission with its
// position, and the target that survives says so in its Limitations field.
const maxSubexpressions = 8

// maxNamedOmissions is how many omitted expressions one Limitations field names.
//
// The rest are counted rather than listed, so the field stays a concise statement
// of what is missing instead of restating every reason. PlanResult.Omissions holds
// all of them.
const maxNamedOmissions = 3

// The reasons an expression detail is omitted. Each is one sentence naming the
// condition, never a guess at the detail it stands in for.
const (
	// omittedNoHost is the reason for an expression that has no target to be
	// carried by.
	omittedNoHost = "the expression is inside a function literal, which is not an annotation target, " +
		"so no enclosing statement or declaration can carry it"
	// omittedNoExcerpt is the reason for an expression the source cannot supply
	// bytes for.
	omittedNoExcerpt = "the expression has no source excerpt this discovery result can supply"
)

// foldExpressions folds every expression result in the report into the annotation of
// the target that encloses it, and returns the omissions it produced in discovery
// order.
//
// It mutates the requests it is given: a host gains its subexpression groups, and a
// host that lost some gains the field saying so. The request set, its order, and its
// targets are unchanged, so widening the level never adds a unit or moves one.
func foldExpressions(file syntax.File, report analysis.Report, requests []annotate.Request,
	hosts map[*syntax.Node]int, sources []analysis.Result, level Detail) []Omission {

	var omissions []Omission
	// missing holds the omissions each host request carries, by request index.
	missing := make(map[int][]Omission, len(hosts))
	placed := make(map[int]int, len(hosts))

	omit := func(host int, result analysis.Result, reason string) {
		omission := Omission{Target: result.Target, Position: result.Target.Range.Start, Reason: reason}
		omissions = append(omissions, omission)
		if host >= 0 {
			missing[host] = append(missing[host], omission)
		}
	}

	for _, result := range report.Results {
		if result.Kind != analysis.TargetExpression {
			continue
		}
		host, ok := enclosingTarget(result.Target, hosts)
		if !ok {
			omit(-1, result, omittedNoHost)
			continue
		}
		if placed[host] >= maxSubexpressions {
			omit(host, result, fmt.Sprintf("the target already carries the budget of %d subexpression groups",
				maxSubexpressions))
			continue
		}
		field, reason, ok := groupFor(file, result, sources[host].Time.Assumptions, level)
		if !ok {
			omit(host, result, reason)
			continue
		}
		annotation := &requests[host].Annotation
		annotation.Fields = append(annotation.Fields, field)
		// A statement with subexpression results becomes a block: the groups are
		// block-only fields, and section 2.5 makes the block the form that carries
		// them. A declaration is already a block.
		annotation.Block = true
		placed[host]++
	}

	for index := range requests {
		if len(missing[index]) > 0 {
			requests[index].Annotation.Fields = append(requests[index].Annotation.Fields,
				limitationsFor(missing[index]))
			// Limitations is a block-only field, so a target that lost every group
			// still becomes a block: the omission has to be visible in the file, not
			// only in the plan.
			requests[index].Annotation.Block = true
		}
		if level == Educational {
			if field, ok := derivationField(sources[index]); ok {
				requests[index].Annotation.Fields = append(requests[index].Annotation.Fields, field)
				requests[index].Annotation.Block = true
			}
			if field, ok := reasonFor(sources[index]); ok {
				requests[index].Annotation.Fields = append(requests[index].Annotation.Fields, field)
				requests[index].Annotation.Block = true
			}
			if fields, ok := guidanceFields(sources[index]); ok {
				requests[index].Annotation.Fields = append(requests[index].Annotation.Fields, fields...)
				requests[index].Annotation.Block = true
			}
		}
	}
	return omissions
}

// enclosingTarget returns the index of the request that carries an expression, or
// reports that there is none.
//
// The walk goes up the expression's own parents and stops at the first node that is
// a target, which is the nearest enclosing statement or declaration and so cannot
// confuse one target's detail with another's. It stops at a function literal too:
// an expression inside a closure belongs to that closure's own statements, and a
// closure is not a target, so an expression a closure holds with no statement of its
// own is reported rather than bubbled out to the declaration outside.
func enclosingTarget(node *syntax.Node, hosts map[*syntax.Node]int) (int, bool) {
	for current := node; current != nil; current = current.Parent {
		if _, closure := current.Node.(*ast.FuncLit); closure {
			return 0, false
		}
		if host, ok := hosts[current]; ok {
			return host, true
		}
	}
	return 0, false
}

// groupFor renders one expression result as a subexpression group: the expression's
// own source as the group's value, and its inclusive time as the continuation lines
// that follow it. It returns the reason the group was omitted when it could not be
// rendered.
//
// The group states the expression's inclusive time and nothing else. No local cost,
// no cumulative cost, no iteration count, and no space measure is invented: the
// analysis reports none of them, and a group that stated one would be a guess.
//
// The assembled group is offered to the serializer, which is the only thing that
// decides whether a payload can be carried. A group it refuses is an omission
// carrying the refusal, so no payload rule is restated here and none can drift.
func groupFor(file syntax.File, result analysis.Result, stated []string, level Detail) (annotate.Field, string, bool) {
	text, ok := file.Excerpt(result.Target)
	if !ok {
		return annotate.Field{}, omittedNoExcerpt, false
	}
	field := excerptField(text)
	// A group is one expression and never one of a proved pair's four targets, so it
	// carries no count and keeps the analysis's own explanation.
	field.Continuations = append(field.Continuations, "inclusive time per execution: "+boundValue(result, nil))
	if result.Time.Certainty == analysis.CertaintyConditional {
		// The group carries the assumptions its own bound depends on, except those
		// the host's Assumptions field already states in the same block: an enclosing
		// operation lists every assumption it is composed of, so repeating one per
		// group would say the same thing once per operand.
		if own := unstated(result.Time.Assumptions, stated); len(own) > 0 {
			field.Continuations = append(field.Continuations, "assumptions: "+join(own))
		}
	}
	if detail := evidenceText(result); detail != "" && level == Educational {
		field.Continuations = append(field.Continuations, "supported by: "+detail)
	}
	candidate := annotate.Annotation{Block: true, Fields: []annotate.Field{field}}
	if _, err := annotate.Serialize(candidate); err != nil {
		return annotate.Field{}, err.Error(), false
	}
	return field, "", true
}

// excerptField splits one source excerpt into the field value and the continuation
// lines that carry the rest of it.
//
// Rule S1 forbids a raw newline in a payload, and rule S4 represents content that
// spans lines as the caller-supplied continuation lines of rule S2, one line per
// continuation. That split is the whole of what this does: the bytes are the
// snapshot's own, in their own order, and nothing is trimmed, escaped, or reordered.
//
// A carriage return is not line content but the ending of a line in a CRLF file, and
// a payload can never carry one, so one is dropped from the end of each line the
// split produces.
func excerptField(text string) annotate.Field {
	lines := strings.Split(text, "\n")
	for index, line := range lines {
		lines[index] = strings.TrimSuffix(line, "\r")
	}
	field := annotate.Field{Label: "Subexpression", Value: lines[0]}
	if len(lines) > 1 {
		field.Continuations = lines[1:]
	}
	return field
}

// unstated returns the assumptions of a group that the enclosing annotation does not
// already state, in the group's own order.
func unstated(want, stated []string) []string {
	var out []string
	for _, assumption := range want {
		listed := false
		for _, other := range stated {
			if assumption == other {
				listed = true
				break
			}
		}
		if !listed {
			out = append(out, assumption)
		}
	}
	return out
}

// evidenceText names the rules that produced a supported bound, and is empty for a
// result the rules do not support, whose explanation the Time value already carries.
func evidenceText(result analysis.Result) string {
	if !result.Time.Supported() || len(result.Time.Evidence) == 0 {
		return ""
	}
	return strings.Join(result.Time.Evidence, "; ")
}

// reasonFor is the explanatory field the educational level adds to a target the
// rules support.
//
// It carries the rules that produced the target's own bound, which is the one part
// of a supported result the annotation states nowhere else. A scan declaration is
// the one unsupported target that gets it, because what its block states is two
// cases and the reason behind each is stated nowhere else. Every other unsupported
// target gets no field: its explanation is already rendered inside its Time value,
// and repeating the same long sentence twice in one block would say nothing new.
func reasonFor(result analysis.Result) (annotate.Field, bool) {
	if cases := result.Cases(); cases != nil {
		return annotate.Field{Label: "Reason",
			Value: join([]string{cases.Best.Reason, cases.Worst.Reason})}, true
	}
	detail := evidenceText(result)
	if detail == "" {
		return annotate.Field{}, false
	}
	return annotate.Field{Label: "Reason", Value: detail}, true
}

// The serializer places the two equations together after subexpression groups.
func derivationField(result analysis.Result) (annotate.Field, bool) {
	lines, ok := result.TriangularDerivation()
	if !ok {
		return annotate.Field{}, false
	}
	return annotate.Field{Label: "Bound", Value: strings.Join(lines, ", and ")}, true
}

// The educational block places each part of the suggestion after Reason.
func guidanceFields(result analysis.Result) ([]annotate.Field, bool) {
	guidance := result.OptimizationAdvice()
	if guidance == nil {
		return nil, false
	}
	return []annotate.Field{
		{Label: "Improvement", Value: guidance.Improvement},
		{Label: "Trade-off", Value: guidance.Tradeoff},
		{Label: "Prerequisites", Value: guidance.Prerequisites},
	}, true
}

// limitationsFor is the concise field a target carries when some of the expression
// detail inside it could not be represented.
//
// It names how much is missing and where, so a reader of the annotated file knows
// the detail was computed and left out rather than never computed. PlanResult.
// Omissions carries every reason.
func limitationsFor(missing []Omission) annotate.Field {
	named := missing
	if len(named) > maxNamedOmissions {
		named = named[:maxNamedOmissions]
	}
	// A reason already named is not named again: one cause usually accounts for
	// every omission in a target, and repeating it per position would bury the one
	// sentence that explains them.
	seen := make(map[string]bool, len(named))
	parts := make([]string, 0, len(named))
	for _, omission := range named {
		if seen[omission.Reason] {
			parts = append(parts, where(omission))
			continue
		}
		seen[omission.Reason] = true
		parts = append(parts, fmt.Sprintf("%s (%s)", where(omission), omission.Reason))
	}
	text := strings.Join(parts, ", ")
	if rest := len(missing) - len(named); rest > 0 {
		text += fmt.Sprintf(", and %d more", rest)
	}
	count := "one expression result"
	if len(missing) > 1 {
		count = fmt.Sprintf("%d expression results", len(missing))
	}
	return annotate.Field{Label: "Limitations",
		Value: count + " inside this target could not be rendered: " + text}
}

// where names an omitted expression's physical position for a message.
func where(omission Omission) string {
	if !omission.Position.Valid() {
		return "an unlocated position"
	}
	return fmt.Sprintf("line %d", omission.Position.Line)
}
