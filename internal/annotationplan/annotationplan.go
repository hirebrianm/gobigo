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
// Expression results are not targets at these levels: a subexpression has no
// standalone insertion point (specification section 5.5), and its result stays
// visible in PlanResult.Report. Nor does a function literal, whose classification
// is per invocation of the literal and which the planner never accepts as a
// target.
//
// An unknown control-flow cost never erases the separately known work inside it:
// the enclosing construct and the statements of its body are distinct targets and
// are requested independently.
//
// # Detail levels
//
// Detail selects the target set, and the unimplemented levels are rejected
// explicitly rather than silently downgraded. An expression-level annotation
// needs verified source excerpts (specification section 5.5), and no verified
// excerpt mechanism exists yet, so expressions and educational are refused with an
// error naming what is implemented.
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
// here states a cumulative estimate, an iteration count, or a space measure.
// Nothing is inferred that the analysis did not report: no missing time case, no
// input-size symbol, no count, and no space claim.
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
	requests, err := requestsFor(report, level)
	if err != nil {
		return PlanResult{}, err
	}
	return PlanResult{Report: report, Requests: requests}, nil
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

// validate rejects a detail level this package does not implement.
//
// The unimplemented levels are named in the error rather than downgraded: a caller
// that asked for expression-level or educational annotations would otherwise receive
// statement-level ones and have no way to tell.
func (d Detail) validate() error {
	switch d.orDefault() {
	case Summary, Blocks, Statements:
		return nil
	case "expressions", "educational":
		return fmt.Errorf("gobigo: the %s detail level is not implemented; an expression-level annotation needs "+
			"verified source excerpts and none is available, so the implemented levels are %s, %s, and %s "+
			"(the default)", d, Summary, Blocks, Statements)
	default:
		return fmt.Errorf("gobigo: %q is not an annotation detail level; the implemented levels are %s, %s, and "+
			"%s (the default)", string(d), Summary, Blocks, Statements)
	}
}
