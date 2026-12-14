// Package annotationplan maps the time results internal/analysis reports onto
// the annotation requests internal/annotate inserts.
//
// It is the link between the two, and nothing else: it decides which of a
// file's analysis results become annotation targets at a detail level, and it
// renders each one as the annotation information the annotate engine knows how to
// serialize and place. It performs no classification and no analysis of its own,
// writes nothing, and decides no insertion point. It does call the existing
// annotate.Serialize, to check that a payload renders and to choose the compact
// form over a block; the markers and wrapping are the serializer's, and actual
// placement stays with the annotate planner. Every bound in every request it
// returns comes from analysis.Analyze, and a request this package emits is never
// pre-filtered for placement safety, so a skip stays a reported skip.
//
// # Targets
//
// One request per target, in discovery order, each targeting the exact
// *syntax.Node analysis reported. Declarations — functions, methods, and
// top-level var, const, and type declarations, imports excluded — receive the
// separated summary block the placement rules require of a declaration target.
// Control structures receive an annotation at the blocks level and above; the
// remaining supported statement targets receive one at the statements level.
//
// No expression is a target of its own at any level: a subexpression has no
// standalone insertion point (specification section 5.5), so an expression result
// is never requested on its own. At the two levels that carry expression detail it
// is folded into the one annotation of the nearest enclosing target instead, and at
// the narrower levels it stays where the report holds it, in PlanResult.Report. Nor
// is a function literal a target: its classification is per invocation of the
// literal, and the placement rules do not accept it.
//
// An unknown control-flow cost never erases the separately known work inside it:
// the enclosing construct and the statements of its body are distinct targets and
// are requested independently.
//
// # Detail levels
//
// Detail selects the target set and the detail each target carries. The target set
// stops widening after statements: expressions and educational annotate the same
// targets, and what they add is content inside each target's one annotation — the
// expression results folded into it, and at educational the reasoning behind a
// supported bound. Any other level is invalid: it is refused by name rather than
// silently downgraded to one of the five.
//
// # Omissions
//
// A piece of expression detail this package cannot represent faithfully is never
// dropped quietly and the source is never rewritten to make it fit. The construct
// keeps its own bytes, and the detail that could not be carried is reported in
// PlanResult.Omissions with the physical position it belongs to and the reason. A
// target that survives with detail missing also carries a concise Limitations field
// saying so, because the Provider callback returns requests alone and a consumer
// reading an annotated file must be able to see that something was left out.
//
// # Honesty
//
// An unknown result is a valid annotation: it renders as an explicit unknown with
// the analysis's own specific reason, never as a constant and never as an
// omission. A conditional bound carries its certainty tag and its assumptions on
// every unit that carries one, which is why such a unit is a block rather than a
// compact line. A failed analysis is an error with no requests, never an empty
// request set: an empty set would ask the refresh lifecycle to remove the
// annotations a file already holds.
//
// Time is reported per entry into the target — per execution of a statement or
// per invocation of a declaration, as internal/analysis documents — so no request
// here states an estimated count, a space measure, or a case qualifier. Every count the
// analysis does establish is carried as its own field and never folded into a bound: a
// proved linear range states its body count, a direct statement of such a body states
// the executions and the cumulative time it performs over one entry into that loop, and
// a recognized halving loop states its body count and its condition count, each scoped
// to one execution of it. Nothing else is inferred that the analysis did not report: no
// missing time case and no input-size symbol beyond the ones the analysis states.
package annotationplan

import (
	"fmt"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// Detail is an annotation detail level: the set of targets a plan covers, and
// therefore the forms the annotations take. The names are the level names of
// specification section 2.5.
type Detail string

const (
	// Summary annotates declarations only, each with a summary block.
	Summary Detail = "summary"
	// Blocks annotates declarations and control structures.
	Blocks Detail = "blocks"
	// Statements annotates declarations and every supported statement target.
	// It is the default level.
	Statements Detail = "statements"
	// Expressions annotates the same targets as statements, and folds each
	// expression result into the one block of the target that encloses it. A
	// statement carrying expression detail becomes a block.
	Expressions Detail = "expressions"
	// Educational is expressions plus the explanatory field behind a supported
	// bound: the rules that produced it.
	Educational Detail = "educational"
)

// The relative widths the detail levels have. A target is requested at a level at
// least as wide as the level that introduced it, which is what lets the target
// selection state one rule per target kind instead of one per level.
const (
	widthSummary = iota
	widthBlocks
	widthStatements
	widthExpressions
	widthEducational
)

// String renders the level, so a message can name it.
func (d Detail) String() string {
	if d == "" {
		return string(Statements)
	}
	return string(d)
}

// PlanResult is the complete mapping of one file's analysis onto annotation
// requests.
type PlanResult struct {
	// Report is the analysis report the requests were derived from, carried so a
	// consumer reads every finding — including the results that are not targets at
	// this level — without analyzing the file again or reading the source a second
	// time.
	Report analysis.Report
	// Requests are the annotation requests, in discovery order, one per target.
	// It is nil when the analysis reported no target at this level.
	Requests []annotate.Request
	// Omissions are the pieces of expression detail this plan computed but could
	// not represent in an annotation, in discovery order. It is nil when nothing
	// was omitted, which is the case at every level that carries no expression
	// detail at all, and whenever an excerpt was carried faithfully.
	Omissions []Omission
}

// Omission is one piece of expression detail the analysis reported and this plan
// could not carry into an annotation.
//
// Nothing is rewritten to make the detail fit: the expression keeps its own source
// bytes, and what is missing is reported here instead of being dropped or
// approximated.
type Omission struct {
	// Target is the expression the omitted detail describes: the exact
	// *syntax.Node analysis reported, never a copy and never a reparse.
	Target *syntax.Node
	// Position is the physical location the expression starts at, invalid when the
	// syntax tree establishes none for it.
	Position syntax.Position
	// Reason states why the detail could not be represented. It is never empty.
	Reason string
}

// Plan analyzes one discovered file and maps its results onto annotation requests
// for a detail level.
//
// The file must be a complete discovery result: an incomplete parse or a missing
// file root is an actionable error with no requests, because a request built from a
// parser-recovered tree could target a construct that is not there. An invalid
// detail level is the same kind of error.
//
// Plan reads nothing, writes nothing, never mutates the file it was given, and
// retains no state between calls. It is safe to call concurrently on distinct
// files, and repeated calls over the same input produce the same requests.
func Plan(file syntax.File, detail Detail) (PlanResult, error) {
	if err := detail.validate(); err != nil {
		return PlanResult{}, err
	}
	return mapFile(file, detail.orDefault())
}

// mapFile analyzes one file and maps its results onto requests for an already
// validated, already defaulted level. Plan and the Provider callback both go
// through it, so the analysis runs once per file either way and the level is
// resolved once by the caller rather than again per request.
func mapFile(file syntax.File, level Detail) (PlanResult, error) {
	report, err := analysis.Analyze(file)
	if err != nil {
		return PlanResult{}, err
	}
	requests, omissions, err := requestsFor(report, level, file)
	if err != nil {
		return PlanResult{}, err
	}
	return PlanResult{Report: report, Requests: requests, Omissions: omissions}, nil
}

// Provider returns the request callback a refresh lifecycle or a workflow run is
// given, for one detail level.
//
// The level is validated once here, before any file is analyzed: an invalid level
// is an error from Provider rather than a failure repeated per file. An empty level
// asks for the default, statements.
//
// The returned callback fits workflow.Annotate directly. It analyzes the clean
// snapshot it is handed and returns that file's requests, through the same mapping
// Plan performs; it captures nothing but the resolved level, keeps no state between
// calls, and performs no second analysis of any file it was not given. A file that
// cannot be analyzed fails the refresh instead of yielding an empty request set that
// would strip the annotations the file already holds.
func Provider(detail Detail) (func(syntax.File) ([]annotate.Request, error), error) {
	if err := detail.validate(); err != nil {
		return nil, err
	}
	level := detail.orDefault()
	return func(file syntax.File) ([]annotate.Request, error) {
		result, err := mapFile(file, level)
		if err != nil {
			return nil, err
		}
		return result.Requests, nil
	}, nil
}

// orDefault returns the level to apply, treating the empty level as the default.
func (d Detail) orDefault() Detail {
	if d == "" {
		return Statements
	}
	return d
}

// width returns the level's position from the narrowest to the widest, so a target
// kind can state the level that introduces it once instead of naming every level
// above it.
//
// The empty level and any level validate has not accepted both resolve to the
// default, which is what keeps an unvalidated caller from being treated as the
// widest level.
func (d Detail) width() int {
	switch d.orDefault() {
	case Summary:
		return widthSummary
	case Blocks:
		return widthBlocks
	case Expressions:
		return widthExpressions
	case Educational:
		return widthEducational
	default:
		return widthStatements
	}
}

// validate rejects a detail level this package does not implement.
//
// A level is named in the error rather than downgraded: a caller that asked for a
// level it misspelled would otherwise receive the default's annotations and have no
// way to tell. The message states which level that default is, so it names the
// level a caller gets by asking for nothing rather than leaving it to be inferred
// from where the level happens to sit in the list.
func (d Detail) validate() error {
	switch d.orDefault() {
	case Summary, Blocks, Statements, Expressions, Educational:
		return nil
	default:
		return fmt.Errorf("gobigo: %q is not a valid annotation detail level; the implemented levels are %s, %s, "+
			"%s (the default), %s, and %s", string(d), Summary, Blocks, Statements, Expressions, Educational)
	}
}
