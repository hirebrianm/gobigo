package checkreport

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"encoding/json/jsontext"
	json "encoding/json/v2"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/complexityqa"
)

// Decode checks the structure and decisions of a completed v1 report.
// It returns an empty Report on error and cannot verify the origin of the data.
func Decode(data []byte) (Report, error) {
	var report Report
	if err := json.Unmarshal(data, &report, json.RejectUnknownMembers(true)); err != nil {
		return Report{}, fmt.Errorf("checkreport: %w", err)
	}
	// encoding/json escapes < > & U+2028 and U+2029 everywhere, so a raw one
	// rules out its output. The scan only picks the escaping to compare against.
	escaped := !bytes.ContainsAny(data, "<>&") && !bytes.Contains(data, []byte("\u2028")) && !bytes.Contains(data, []byte("\u2029"))
	encoded, err := json.Marshal(report, jsontext.EscapeForHTML(escaped), jsontext.EscapeForJS(escaped))
	if err != nil {
		return Report{}, fmt.Errorf("checkreport: cannot re-encode the decoded report: %w", err)
	}
	// The usual CLI output needs only a byte comparison without the final newline.
	if !bytes.Equal(bytes.TrimSpace(data), encoded) {
		same, err := sameValue(data, encoded)
		if err != nil {
			return Report{}, err
		}
		if !same {
			return Report{}, errors.New("checkreport: missing, null or incorrectly named field in the report")
		}
	}
	if err := validate(report); err != nil {
		return Report{}, err
	}
	return report, nil
}

// sameValue allows reordered objects while distinguishing null and omitted fields from zero values.
func sameValue(input, generated []byte) (bool, error) {
	want := jsontext.Value(input).Clone()
	if err := want.Canonicalize(); err != nil {
		return false, fmt.Errorf("checkreport: %w", err)
	}
	got := jsontext.Value(generated)
	if err := got.Canonicalize(); err != nil {
		return false, fmt.Errorf("checkreport: cannot canonicalize the re-encoded report: %w", err)
	}
	return bytes.Equal(want, got), nil
}

func validate(report Report) error {
	if report.Schema != Schema {
		return fmt.Errorf("checkreport: schema: unsupported version %q", excerpt(report.Schema))
	}
	if report.Mode != "file" && report.Mode != "package" {
		return fmt.Errorf("checkreport: mode: unknown %q", excerpt(report.Mode))
	}
	budget, ok := budgetOf(report.Budget)
	if !ok {
		return fmt.Errorf("checkreport: budget: unknown %q", excerpt(report.Budget))
	}
	switch report.Outcome {
	case "pass", "needs_improvement", "inconclusive":
	default:
		return fmt.Errorf("checkreport: outcome: unknown %q", excerpt(report.Outcome))
	}
	if report.TypeGaps < 0 {
		return fmt.Errorf("checkreport: type_gaps: %d", report.TypeGaps)
	}
	selected, err := filesOf(report)
	if err != nil {
		return err
	}
	run, err := declarationsOf(report, selected, budget)
	if err != nil {
		return err
	}
	return agrees(report, complexityqa.Aggregate(budget, run, 0, report.TypeGaps))
}

// filesOf maps each input path to its selection status, including context files.
func filesOf(report Report) (map[string]bool, error) {
	selected := make(map[string]bool, len(report.Files))
	gaps := 0
	for i, file := range report.Files {
		at := fmt.Sprintf("files[%d]", i)
		if file.Path == "" {
			return nil, fmt.Errorf("checkreport: %s.path: empty", at)
		}
		if _, twice := selected[file.Path]; twice {
			return nil, fmt.Errorf("checkreport: %s.path: %q is listed twice", at, excerpt(file.Path))
		}
		if file.Imports < 0 {
			return nil, fmt.Errorf("checkreport: %s.imports: %d", at, file.Imports)
		}
		if report.Mode == "file" && !file.Selected {
			return nil, fmt.Errorf("checkreport: %s.selected: a file-mode check selects every file it lists", at)
		}
		if file.TypeGap {
			gaps++
		}
		selected[file.Path] = file.Selected
	}
	if gaps != report.TypeGaps {
		return nil, fmt.Errorf("checkreport: type_gaps: %d, the files list marks %d file(s) with a type gap", report.TypeGaps, gaps)
	}
	return selected, nil
}

// declarationsOf rebuilds the run for the budget evaluator to verify.
func declarationsOf(report Report, selected map[string]bool, budget complexityqa.Budget) (complexityqa.Run, error) {
	// Each capacity is the length of the decoded list it fills, never a counter
	// in the document, which stays untrusted until agrees checks it.
	run := complexityqa.Run{
		Findings: make([]complexityqa.Finding, 0, len(report.Findings)),
		Skipped:  make([]complexityqa.Skipped, 0, len(report.Skipped)),
		Partial:  make([]complexityqa.Partial, 0, len(report.Partial)),
	}
	for i, finding := range report.Findings {
		at := fmt.Sprintf("findings[%d]", i)
		if err := identity(at, finding.File, finding.Name, finding.Line, selected); err != nil {
			return run, err
		}
		bound, err := boundOf(at+".time", finding.Time)
		if err != nil {
			return run, err
		}
		verdict, err := verdictOf(at, finding.Verdict)
		if err != nil {
			return run, err
		}
		fact, err := verdictOfTime(at, finding.Verdict, budget, bound)
		if err != nil {
			return run, err
		}
		declaration := complexityqa.Declaration{
			File: finding.File, Name: finding.Name, Line: finding.Line, Bound: bound, Reason: finding.Reason,
		}
		run.Findings = append(run.Findings, complexityqa.Finding{
			Declaration: declaration,
			Verdict:     verdict,
			Fact:        fact,
			Conditional: bound.Certainty == analysis.CertaintyConditional,
			Reason:      finding.Reason,
		})
	}
	for i, entry := range report.Skipped {
		at := fmt.Sprintf("skipped[%d]", i)
		if err := identity(at, entry.File, entry.Name, entry.Line, selected); err != nil {
			return run, err
		}
		if entry.DirectiveLine <= 0 {
			return run, fmt.Errorf("checkreport: %s.directive_line: %d is not a physical line", at, entry.DirectiveLine)
		}
		if strings.TrimSpace(entry.Reason) == "" {
			return run, fmt.Errorf("checkreport: %s.reason: an exclusion states its reason", at)
		}
		run.Skipped = append(run.Skipped, complexityqa.Skipped{
			Declaration: complexityqa.Declaration{File: entry.File, Name: entry.Name, Line: entry.Line},
			Reason:      entry.Reason,
			Line:        entry.DirectiveLine,
		})
	}
	for i, entry := range report.Partial {
		at := fmt.Sprintf("partial[%d]", i)
		if err := identity(at, entry.File, entry.Name, entry.Line, selected); err != nil {
			return run, err
		}
		// The declaration's own time is coverage context, never a verdict, so it
		// is checked for structure and self-consistency and no verdict is
		// recomputed for it.
		if _, err := boundOf(at+".time", entry.Time); err != nil {
			return run, err
		}
		if len(entry.Excluded) == 0 {
			return run, fmt.Errorf("checkreport: %s.excluded: a partial declaration excludes at least one statement", at)
		}
		partial := complexityqa.Partial{
			Declaration: complexityqa.Declaration{File: entry.File, Name: entry.Name, Line: entry.Line},
			Excluded:    make([]complexityqa.Excluded, 0, len(entry.Excluded)),
			Assessed:    make([]complexityqa.Assessed, 0, len(entry.Assessed)),
		}
		for j, excluded := range entry.Excluded {
			eat := fmt.Sprintf("%s.excluded[%d]", at, j)
			if excluded.Line <= 0 {
				return run, fmt.Errorf("checkreport: %s.line: %d is not a physical line", eat, excluded.Line)
			}
			if strings.TrimSpace(excluded.Reason) == "" {
				return run, fmt.Errorf("checkreport: %s.reason: an exclusion states its reason", eat)
			}
			partial.Excluded = append(partial.Excluded, complexityqa.Excluded{Line: excluded.Line, Reason: excluded.Reason})
		}
		for j, assessed := range entry.Assessed {
			sat := fmt.Sprintf("%s.assessed[%d]", at, j)
			if assessed.Line <= 0 {
				return run, fmt.Errorf("checkreport: %s.line: %d is not a physical line", sat, assessed.Line)
			}
			bound, err := boundOf(sat+".time", assessed.Time)
			if err != nil {
				return run, err
			}
			if assessed.Verdict == "missing" {
				// A missing statement carries no result, so it states no bound.
				if !isUnknownTime(assessed.Time) {
					return run, fmt.Errorf("checkreport: %s.time: a missing statement states no bound", sat)
				}
				partial.Assessed = append(partial.Assessed, complexityqa.Assessed{
					Line: assessed.Line, Bound: bound, Reason: assessed.Reason, Missing: true,
				})
				continue
			}
			verdict, err := verdictOf(sat, assessed.Verdict)
			if err != nil {
				return run, err
			}
			fact, err := verdictOfTime(sat, assessed.Verdict, budget, bound)
			if err != nil {
				return run, err
			}
			partial.Assessed = append(partial.Assessed, complexityqa.Assessed{
				Line: assessed.Line, Bound: bound, Verdict: verdict, Fact: fact,
				Conditional: bound.Certainty == analysis.CertaintyConditional, Reason: assessed.Reason,
			})
		}
		run.Partial = append(run.Partial, partial)
	}
	return run, nil
}

func identity(at, file, name string, line int, selected map[string]bool) error {
	if !selected[file] {
		return fmt.Errorf("checkreport: %s.file: %q is not a selected input", at, excerpt(file))
	}
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("checkreport: %s.name: blank", at)
	}
	if line <= 0 {
		return fmt.Errorf("checkreport: %s.line: %d is not a physical line", at, line)
	}
	return nil
}

// boundOf reconstructs a time bound. Conditional formulas also need valid dimensions.
func boundOf(at string, time Time) (analysis.Bound, error) {
	kind, ok := kindOf(time.Kind)
	if !ok {
		return analysis.Bound{}, fmt.Errorf("checkreport: %s.kind: unknown %q", at, excerpt(time.Kind))
	}
	growth, ok := growthOf(time.Growth)
	if !ok {
		return analysis.Bound{}, fmt.Errorf("checkreport: %s.growth: unknown %q", at, excerpt(time.Growth))
	}
	certainty, ok := certaintyOf(time.Certainty)
	if !ok {
		return analysis.Bound{}, fmt.Errorf("checkreport: %s.certainty: unknown %q", at, excerpt(time.Certainty))
	}
	if isUnknownTime(time) {
		return analysis.Bound{}, nil
	}
	if time.Kind == "unknown" || time.Growth == "unknown" || time.Certainty == "unknown" {
		return analysis.Bound{}, fmt.Errorf("checkreport: %s: an unknown time carries no expression, sizes, evidence or assumptions", at)
	}
	if time.Kind == "o" {
		return analysis.Bound{}, fmt.Errorf("checkreport: %s.kind: %q is a cumulative annotation's relation; a check finding states only Θ", at, time.Kind)
	}
	if time.Expression == "" {
		return analysis.Bound{}, fmt.Errorf("checkreport: %s.expression: empty", at)
	}
	if len(time.Evidence) == 0 {
		return analysis.Bound{}, fmt.Errorf("checkreport: %s.evidence: a stated bound names its evidence", at)
	}
	for _, evidence := range time.Evidence {
		if strings.TrimSpace(evidence) == "" {
			return analysis.Bound{}, fmt.Errorf("checkreport: %s.evidence: a blank entry names no rule", at)
		}
	}
	if certainty == analysis.CertaintyEstablished && len(time.Assumptions) > 0 {
		return analysis.Bound{}, fmt.Errorf("checkreport: %s.assumptions: an established bound rests on none", at)
	}
	if certainty == analysis.CertaintyConditional && len(time.Assumptions) == 0 {
		return analysis.Bound{}, fmt.Errorf("checkreport: %s.assumptions: a conditional bound lists what it rests on", at)
	}
	for _, assumption := range time.Assumptions {
		if strings.TrimSpace(assumption) == "" {
			return analysis.Bound{}, fmt.Errorf("checkreport: %s.assumptions: a blank entry states no assumption", at)
		}
	}
	want, ok := sizesOf(growth)
	if !ok || len(time.Dimensions) != want {
		return analysis.Bound{}, fmt.Errorf("checkreport: %s.dimensions: %s states %d size(s), the document lists %d", at, time.Growth, want, len(time.Dimensions))
	}
	for _, dimension := range time.Dimensions {
		if strings.TrimSpace(dimension.Name) == "" || strings.TrimSpace(dimension.Symbol) == "" {
			return analysis.Bound{}, fmt.Errorf("checkreport: %s.dimensions: a size names its parameter and its symbol", at)
		}
	}
	bound := analysis.Bound{
		Kind: kind, Expression: time.Expression, Growth: growth, Certainty: certainty,
		Evidence: time.Evidence, Assumptions: time.Assumptions,
	}
	if want > 0 {
		bound.Dimension = stateOf(time.Dimensions[0])
	}
	if want > 1 {
		bound.InnerDimension = stateOf(time.Dimensions[1])
	}
	// A conditional fact can have a valid growth class without being established.
	if fact := complexityqa.FactOf(complexityqa.Declaration{Bound: bound}); fact.Growth == complexityqa.GrowthUnknown {
		return analysis.Bound{}, fmt.Errorf("checkreport: %s: the stated expression, sizes and growth class do not agree", at)
	}
	return bound, nil
}

func stateOf(dimension Dimension) analysis.Dimension {
	return analysis.Dimension{Name: dimension.Name, Symbol: dimension.Symbol, Definition: dimension.Definition}
}

func isUnknownTime(time Time) bool {
	return time.Kind == "unknown" && time.Growth == "unknown" && time.Certainty == "unknown" &&
		time.Expression == "" && len(time.Dimensions) == 0 && len(time.Assumptions) == 0 && len(time.Evidence) == 0
}

// agrees verifies counts and the outcome. Operational failures have no JSON report.
func agrees(report Report, summary complexityqa.Summary) error {
	counts := []struct {
		at   string
		got  int
		want int
	}{
		{"counts.evaluated", report.Counts.Evaluated, summary.Counts.Evaluated},
		{"counts.within", report.Counts.Within, summary.Counts.Within},
		{"counts.over", report.Counts.Over, summary.Counts.Over},
		{"counts.inconclusive", report.Counts.Inconclusive, summary.Counts.Inconclusive},
		{"counts.established", report.Counts.Established, summary.Counts.Established},
		{"counts.conditional", report.Counts.Conditional, summary.Counts.Conditional},
		{"counts.unknown", report.Counts.Unknown, summary.Counts.Unknown},
		{"statements.total", report.Statements.Total, summary.Statements.Total},
		{"statements.within", report.Statements.Within, summary.Statements.Within},
		{"statements.over", report.Statements.Over, summary.Statements.Over},
		{"statements.inconclusive", report.Statements.Inconclusive, summary.Statements.Inconclusive},
		{"statements.missing", report.Statements.Missing, summary.Statements.Missing},
		{"statements.excluded", report.Statements.Excluded, summary.Statements.Excluded},
	}
	for _, count := range counts {
		if count.got != count.want {
			return fmt.Errorf("checkreport: %s: %d, expected %d from the entries", count.at, count.got, count.want)
		}
	}
	if outcome := outcomeName(summary.Outcome); outcome != report.Outcome {
		return fmt.Errorf("checkreport: outcome: %q does not follow from the findings", report.Outcome)
	}
	return nil
}

func verdictOfTime(at, stated string, budget complexityqa.Budget, bound analysis.Bound) (complexityqa.Fact, error) {
	fact := complexityqa.FactOf(complexityqa.Declaration{Bound: bound})
	if want := verdictName(complexityqa.Compare(budget, fact)); stated != want {
		return fact, fmt.Errorf("checkreport: %s.verdict: %q does not follow from the time against the budget; it is %q", at, stated, want)
	}
	return fact, nil
}

func budgetOf(name string) (complexityqa.Budget, bool) {
	switch name {
	case "constant":
		return complexityqa.Budget{Kind: complexityqa.BudgetConstantTime}, true
	case "none":
		return complexityqa.Budget{}, true
	}
	return complexityqa.Budget{}, false
}

// verdictOf states the verdict one wire name carries. "missing" belongs to an
// assessed statement alone and is handled before this is reached.
func verdictOf(at, name string) (complexityqa.Verdict, error) {
	switch name {
	case "within":
		return complexityqa.VerdictWithin, nil
	case "over":
		return complexityqa.VerdictOver, nil
	case "inconclusive":
		return complexityqa.VerdictInconclusive, nil
	}
	return complexityqa.VerdictNone, fmt.Errorf("checkreport: %s.verdict: unknown %q", at, excerpt(name))
}

func kindOf(name string) (analysis.Kind, bool) {
	switch name {
	case "theta":
		return analysis.Theta, true
	case "o":
		return analysis.BigO, true
	case "unknown":
		return analysis.Unknown, true
	}
	return analysis.Unknown, false
}

func growthOf(name string) (analysis.Growth, bool) {
	switch name {
	case "constant":
		return analysis.GrowthConstant, true
	case "logarithmic":
		return analysis.GrowthLogarithmic, true
	case "linear":
		return analysis.GrowthLinear, true
	case "nested":
		return analysis.GrowthNestedRanges, true
	case "sequential":
		return analysis.GrowthSequentialRanges, true
	case "triangular":
		return analysis.GrowthTriangular, true
	case "unknown":
		return analysis.GrowthNone, true
	}
	return analysis.GrowthNone, false
}

func certaintyOf(name string) (analysis.Certainty, bool) {
	switch name {
	case "established":
		return analysis.CertaintyEstablished, true
	case "conditional":
		return analysis.CertaintyConditional, true
	case "unknown":
		return analysis.CertaintyUnknown, true
	}
	return analysis.CertaintyUnknown, false
}

func sizesOf(growth analysis.Growth) (int, bool) {
	switch growth {
	case analysis.GrowthConstant:
		return 0, true
	case analysis.GrowthLogarithmic, analysis.GrowthLinear, analysis.GrowthTriangular:
		return 1, true
	case analysis.GrowthNestedRanges, analysis.GrowthSequentialRanges:
		return 2, true
	}
	return 0, false
}

// excerptBounds is the most bytes an error quotes from unchecked input, so a
// document carrying a huge member cannot make the refusal carry it whole.
const excerptBounds = 48

// excerpt bounds one unchecked string for an error message. The cut lands on a
// rune boundary, and the ellipsis marks the rest as withheld.
func excerpt(s string) string {
	if len(s) <= excerptBounds {
		return s
	}
	cut := excerptBounds
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}
