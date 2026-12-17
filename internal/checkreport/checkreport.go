// Package checkreport maps completed budget checks to versioned JSON.
// Exit statuses 0, 2 and 3 all have reports. Operational failures do not.
// The evaluator supplies all decisions, counts and exemptions.
package checkreport

import (
	"slices"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/complexityqa"
)

// Schema is the version of this report's JSON contract. It is the first key of
// every Report, so a reader can tell which contract to decode against.
const Schema = "gobigo.check/v1"

// Report is the whole machine report of one completed check.
type Report struct {
	Schema     string     `json:"schema"`
	Mode       string     `json:"mode"`
	Budget     string     `json:"budget"`
	Outcome    string     `json:"outcome"`
	Counts     Counts     `json:"counts"`
	Statements Statements `json:"statements"`
	TypeGaps   int        `json:"type_gaps"`
	Files      []File     `json:"files"`
	Findings   []Finding  `json:"findings"`
	Skipped    []Skipped  `json:"skipped"`
	Partial    []Partial  `json:"partial"`
}

// Counts holds how many evaluated declarations reached each verdict and the
// split of their bounds by certainty. These are declarations only: statement
// tallies live in Statements.
type Counts struct {
	Evaluated    int `json:"evaluated"`
	Within       int `json:"within"`
	Over         int `json:"over"`
	Inconclusive int `json:"inconclusive"`
	Established  int `json:"established"`
	Conditional  int `json:"conditional"`
	Unknown      int `json:"unknown"`
}

// Statements holds how many direct statements a run's partially checked
// declarations had assessed, split by what each assessment reached.
type Statements struct {
	Total        int `json:"total"`
	Within       int `json:"within"`
	Over         int `json:"over"`
	Inconclusive int `json:"inconclusive"`
	Missing      int `json:"missing"`
	Excluded     int `json:"excluded"`
}

// File is one file the check saw, as the caller supplies it.
type File struct {
	Path     string `json:"path"`
	Selected bool   `json:"selected"`
	TypeGap  bool   `json:"type_gap"`
	Imports  int    `json:"imports"`
}

// Finding is one declaration's outcome against the selected budget. The time
// below is the measured bound the analysis reported, kept distinct from the
// verdict: a verdict can be inconclusive while the time still states what was
// measured.
type Finding struct {
	File    string `json:"file"`
	Name    string `json:"name"`
	Line    int    `json:"line"`
	Verdict string `json:"verdict"`
	Time    Time   `json:"time"`
	Reason  string `json:"reason"`
}

// Skipped is one declaration a directive excluded from budget evaluation
// entirely.
type Skipped struct {
	File          string `json:"file"`
	Name          string `json:"name"`
	Line          int    `json:"line"`
	DirectiveLine int    `json:"directive_line"`
	Reason        string `json:"reason"`
}

// Partial is one declaration the check assessed statement by statement because
// a directive excluded one or more of its direct statements. It is a coverage
// statement, never a certificate about the declaration as a whole, so it
// carries the declaration's measured time and no declaration verdict.
type Partial struct {
	File     string     `json:"file"`
	Name     string     `json:"name"`
	Line     int        `json:"line"`
	Time     Time       `json:"time"`
	Excluded []Excluded `json:"excluded"`
	Assessed []Assessed `json:"assessed"`
}

// Excluded is one direct statement a directive excluded from assessment.
type Excluded struct {
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

// Assessed is one direct statement of a partially checked declaration and the
// outcome the check reached for it. A statement with no analysis result has
// verdict "missing" and unknown time.
type Assessed struct {
	Line    int    `json:"line"`
	Verdict string `json:"verdict"`
	Time    Time   `json:"time"`
	Reason  string `json:"reason"`
}

// Time is one measured bound: the asymptotic relation, the growth class, the
// expression a reader reads, and the evidence and assumptions behind it.
type Time struct {
	Kind        string      `json:"kind"`
	Growth      string      `json:"growth"`
	Expression  string      `json:"expression"`
	Certainty   string      `json:"certainty"`
	Dimensions  []Dimension `json:"dimensions"`
	Assumptions []string    `json:"assumptions"`
	Evidence    []string    `json:"evidence"`
}

// Dimension is one input size a bound is stated in.
type Dimension struct {
	Name       string `json:"name"`
	Symbol     string `json:"symbol"`
	Definition string `json:"definition"`
}

// New builds the report for one completed check from the summary Aggregate
// produced and the per-file facts the caller supplies. It is pure: the input
// order is the report order, nothing in the summary is mutated or shared, and
// every list in the result is non-nil so it encodes as [] rather than null.
func New(summary complexityqa.Summary, packageMode bool, files []File) Report {
	report := Report{
		Schema:   Schema,
		Mode:     modeName(packageMode),
		Budget:   budgetName(summary.Budget),
		Outcome:  outcomeName(summary.Outcome),
		TypeGaps: summary.TypeGaps,
		Files:    make([]File, len(files)),
	}
	copy(report.Files, files)
	report.Counts = Counts{
		Evaluated:    summary.Counts.Evaluated,
		Within:       summary.Counts.Within,
		Over:         summary.Counts.Over,
		Inconclusive: summary.Counts.Inconclusive,
		Established:  summary.Counts.Established,
		Conditional:  summary.Counts.Conditional,
		Unknown:      summary.Counts.Unknown,
	}
	report.Statements = Statements{
		Total:        summary.Statements.Total,
		Within:       summary.Statements.Within,
		Over:         summary.Statements.Over,
		Inconclusive: summary.Statements.Inconclusive,
		Missing:      summary.Statements.Missing,
		Excluded:     summary.Statements.Excluded,
	}
	report.Findings = findings(summary.Findings)
	report.Skipped = skipped(summary.Skipped)
	report.Partial = partials(summary.Partial)
	return report
}

// findings projects the evaluated declarations, in order.
func findings(in []complexityqa.Finding) []Finding {
	out := make([]Finding, 0, len(in))
	for _, finding := range in {
		out = append(out, Finding{
			File:    finding.Declaration.File,
			Name:    finding.Declaration.Name,
			Line:    finding.Declaration.Line,
			Verdict: verdictName(finding.Verdict),
			Time:    timeOf(finding.Declaration.Bound),
			Reason:  finding.Reason,
		})
	}
	return out
}

// skipped projects the wholly excluded declarations, in order.
func skipped(in []complexityqa.Skipped) []Skipped {
	out := make([]Skipped, 0, len(in))
	for _, entry := range in {
		out = append(out, Skipped{
			File:          entry.Declaration.File,
			Name:          entry.Declaration.Name,
			Line:          entry.Declaration.Line,
			DirectiveLine: entry.Line,
			Reason:        entry.Reason,
		})
	}
	return out
}

// partials projects the statement-by-statement declarations, in order. The
// declaration keeps its measured time and gains no verdict; assessed statements
// keep source order, and one with no result reads as missing with unknown time.
func partials(in []complexityqa.Partial) []Partial {
	out := make([]Partial, 0, len(in))
	for _, entry := range in {
		partial := Partial{
			File:     entry.Declaration.File,
			Name:     entry.Declaration.Name,
			Line:     entry.Declaration.Line,
			Time:     timeOf(entry.Declaration.Bound),
			Excluded: make([]Excluded, 0, len(entry.Excluded)),
			Assessed: make([]Assessed, 0, len(entry.Assessed)),
		}
		for _, excluded := range entry.Excluded {
			partial.Excluded = append(partial.Excluded, Excluded{
				Line:   excluded.Line,
				Reason: excluded.Reason,
			})
		}
		for _, assessed := range entry.Assessed {
			time := timeOf(assessed.Bound)
			verdict := verdictName(assessed.Verdict)
			if assessed.Missing {
				// Nothing was established for the statement, so its coverage is
				// incomplete rather than unknown: state both plainly.
				verdict = "missing"
				time = unknownTime()
			}
			partial.Assessed = append(partial.Assessed, Assessed{
				Line:    assessed.Line,
				Verdict: verdict,
				Time:    time,
				Reason:  assessed.Reason,
			})
		}
		out = append(out, partial)
	}
	return out
}

// timeOf states one measured bound. An absent or unsupported bound states
// nothing: unknown in every slot, with empty expression and arrays.
func timeOf(bound analysis.Bound) Time {
	if !bound.Supported() {
		return unknownTime()
	}
	time := Time{
		Kind:        kindName(bound.Kind),
		Growth:      growthName(bound.Growth),
		Expression:  bound.Expression,
		Certainty:   bound.Certainty.String(),
		Dimensions:  make([]Dimension, 0, 2),
		Assumptions: slices.Clone(bound.Assumptions),
		Evidence:    slices.Clone(bound.Evidence),
	}
	if time.Assumptions == nil {
		time.Assumptions = []string{}
	}
	if time.Evidence == nil {
		time.Evidence = []string{}
	}
	// The bound states its sizes in order: the single size first, then the
	// second independent size a two-size class carries.
	if bound.Dimension != (analysis.Dimension{}) {
		time.Dimensions = append(time.Dimensions, dimensionOf(bound.Dimension))
	}
	if bound.InnerDimension != (analysis.Dimension{}) {
		time.Dimensions = append(time.Dimensions, dimensionOf(bound.InnerDimension))
	}
	return time
}

// unknownTime is the time of a bound that asserts nothing.
func unknownTime() Time {
	return Time{
		Kind:        "unknown",
		Growth:      "unknown",
		Certainty:   "unknown",
		Dimensions:  []Dimension{},
		Assumptions: []string{},
		Evidence:    []string{},
	}
}

// dimensionOf projects one input size.
func dimensionOf(dimension analysis.Dimension) Dimension {
	return Dimension{
		Name:       dimension.Name,
		Symbol:     dimension.Symbol,
		Definition: dimension.Definition,
	}
}

// modeName names the check's scope for the report.
func modeName(packageMode bool) string {
	if packageMode {
		return "package"
	}
	return "file"
}

// budgetName names the budget the summary evaluated against.
func budgetName(budget complexityqa.Budget) string {
	if budget.Selected() {
		return "constant"
	}
	return "none"
}

// outcomeName names the run's decision. Anything Aggregate did not decide —
// which a completed run never leaves — reads as inconclusive, so a report can
// never claim a pass it does not carry.
func outcomeName(outcome complexityqa.Outcome) string {
	switch outcome {
	case complexityqa.OutcomePass:
		return "pass"
	case complexityqa.OutcomeNeedsImprovement:
		return "needs_improvement"
	default:
		return "inconclusive"
	}
}

// verdictName names one budget verdict for the report.
func verdictName(verdict complexityqa.Verdict) string {
	switch verdict {
	case complexityqa.VerdictWithin:
		return "within"
	case complexityqa.VerdictOver:
		return "over"
	default:
		// Inconclusive and everything undecided fail closed the same way: the
		// comparison decided nothing.
		return "inconclusive"
	}
}

// kindName names the asymptotic relation for the report.
func kindName(kind analysis.Kind) string {
	switch kind {
	case analysis.Theta:
		return "theta"
	case analysis.BigO:
		return "o"
	default:
		return "unknown"
	}
}

// growthName names the growth class in the report's time categories. Space
// classes and anything else assert no time category and read as unknown.
func growthName(growth analysis.Growth) string {
	switch growth {
	case analysis.GrowthConstant:
		return "constant"
	case analysis.GrowthLogarithmic:
		return "logarithmic"
	case analysis.GrowthLinear:
		return "linear"
	case analysis.GrowthNestedRanges:
		return "nested"
	case analysis.GrowthSequentialRanges:
		return "sequential"
	case analysis.GrowthTriangular:
		return "triangular"
	default:
		return "unknown"
	}
}
