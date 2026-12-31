package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/report"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
	"github.com/hirebrianm/gobigo/internal/targets"
)

// base is the resolution base both analysis commands use. It is the current
// directory, which target selection resolves to a physical path before it selects
// anything; relative targets are resolved against it and nothing changes the
// process working directory.
const base = "."

// model is stated once per invocation, because it bounds every result of the run
// and of every file in it. It stays short: a note that outweighs the report it
// introduces is noise, and the per-result reasons carry the specifics.
const model = "Bounds are inclusive: per invocation of a function or closure, and per execution of a " +
	"statement or expression. Files are checked in isolation, so uncovered work stays unknown."

// The generic loop diagnostic would contradict the counts a counted-but-uncost loop
// shows beside it, so the one accurate for that result stands in its place.
const triangularReason = "the iteration counts of this loop are known under an assumption, " +
	"but its inclusive time is not"

// runAnalysis implements analyze and explain. The two differ only in what they
// print: analyze summarizes the named declarations, and explain adds every
// statement, expression, and function literal result with the evidence behind it.
// Both select once, load read-only, discover, and analyze; neither writes,
// builds, resolves a dependency, or executes anything analyzed.
func runAnalysis(command string, args []string, stdout, stderr io.Writer) int {
	r := runner{stdout: stdout, stderr: stderr, detail: command == "explain"}

	rest, packageMode, problem := takePackageFlag(args)
	if problem != "" {
		r.fail("gobigo: " + command + ": " + problem)
		return exitFailure
	}
	r.packageMode = packageMode

	list, help, problem := parseTargets(rest)
	if problem != "" {
		r.fail("gobigo: " + command + ": " + problem)
		return exitFailure
	}
	if help {
		return printText(stdout, commandUsage(command))
	}
	if len(list) == 0 {
		// A missing target is a usage error, never an implicit current directory.
		r.fail("gobigo: " + command + ": no targets specified; name a Go file, a directory, or a recursive pattern")
		return exitFailure
	}

	origin, err := targets.NewDisplayBase(base)
	if err != nil {
		r.fail("gobigo: " + command + ": cannot resolve the current directory: " + report.Escape(err.Error()))
		return exitFailure
	}
	r.origin = origin

	selected, err := targets.Select(base, list)
	if err != nil {
		// A selection error can quote a target or a path, so it is escaped like
		// any other text the user or the file system supplied.
		r.fail("gobigo: " + command + ": " + report.Escape(err.Error()))
		return exitFailure
	}
	r.diagnostics(selected.Diagnostics)
	if len(selected.Files) == 0 && !r.packageMode {
		// Nothing was selected. A target selection refused to honour has already
		// failed the run above; when selection only skipped what it is designed to
		// skip, the notices above are the whole answer and the run is clean, because
		// there is no report to give for a file it was told not to read. A
		// --package run falls through instead: the group runner fails it when no
		// selected file is an active source.
		if r.failed {
			return exitFailure
		}
		return exitSuccess
	}
	if r.packageMode {
		r.note(r.stdout, packageModel)
		r.runPackage(selected.Files, r.packageSection)
		if r.failed {
			return exitFailure
		}
		return exitSuccess
	}
	r.note(r.stdout)
	for _, path := range selected.Files {
		r.file(path)
	}
	if r.failed {
		return exitFailure
	}
	return exitSuccess
}

// Context files contribute limitations but no results of their own. Analyze
// summarizes them; explain lists every type error, so it states the file's path
// and the full detail instead of pointing at explain, which is already running.
func (r *runner) packageSection(found packageEvidence) {
	if found.selected {
		r.section(found.display, found.file, found.report)
		return
	}
	if !r.detail {
		r.fileLimitations(found.display, found.file, found.report)
		return
	}
	imports := importsOf(found.file)
	if len(imports) == 0 && !typeGap(found.report) {
		return
	}
	text := report.WrapUnder("",
		fmt.Sprintf("%s: analyzed with limitations:", report.Escape(found.display))) + "\n"
	if len(imports) > 0 {
		text += block("    ", "imports were not loaded", imports)
	}
	if len(found.report.TypeErrors) > 0 {
		text += r.typeErrors(found.report.TypeErrors)
	}
	if len(imports) > 0 && typeGap(found.report) {
		text += report.WrapUnder("    ", importCaveat) + "\n"
	}
	r.write(r.stdout, text)
}

// parseTargets validates a command's arguments and returns its targets. Only -h,
// --help, and -- are recognised: anything else beginning with "-" is an unknown
// flag and is reported rather than read as a target. A lone "-" is a target,
// because it names a file. Everything after "--" is a target and nothing after it
// is a flag, so a name that begins with "-" can be given and the targets named
// before the separator are kept.
func parseTargets(args []string) (list []string, help bool, problem string) {
	afterSeparator := false
	for _, arg := range args {
		switch {
		case afterSeparator:
			list = append(list, arg)
		case arg == "--":
			afterSeparator = true
		case arg == "-h" || arg == "--help":
			help = true
		case len(arg) > 1 && arg[0] == '-':
			return nil, false, fmt.Sprintf("unknown flag %q; name a Go file, a directory, or a recursive "+
				"pattern, or use -- before a name that begins with %q", arg, "-")
		default:
			list = append(list, arg)
		}
	}
	return list, help, ""
}

// runner carries one invocation's output state. Every write is checked, and a
// failed write fails the run: a report that did not reach the user is not a
// successful report.
type runner struct {
	// origin names the directory this invocation reports paths against, in the
	// stored spelling selection gives the paths beneath it.
	origin *targets.DisplayBase
	stdout io.Writer
	stderr io.Writer
	detail bool
	failed bool
	// targets holds the targets the invocation named, kept by the commands whose
	// argument shape differs from analyze and explain's so they can share the
	// selection, loading, and diagnostic flow below.
	targets []string
	// packageMode enables read-only sibling context.
	packageMode bool
	// jsonMode makes check emit one compact JSON report on stdout and no prose or
	// progress, for the commands whose argument shape accepts --json.
	jsonMode bool
}

// A failed or incomplete write makes the command fail.
func (r *runner) write(stream io.Writer, text string) bool {
	if writeText(stream, text) != nil {
		r.failed = true
		return false
	}
	return true
}

// fail reports one failure on standard error and fails the run.
func (r *runner) fail(lead string) {
	r.failed = true
	r.write(r.stderr, lead+"\n")
}

// note states the model once for the whole run, on the stream a command reports
// on: stdout for the read-only commands, whose stdout carries the report itself,
// and stderr for the write commands, whose stdout carries only planned diffs.
// The text defaults to the analysis model; check states the model of what it
// evaluates rather than repeating one it does not use.
func (r *runner) note(stream io.Writer, text ...string) {
	if len(text) == 0 {
		text = []string{model}
	}
	r.write(stream, block("", "Note", text))
}

// diagnostics reports every diagnostic selection produced. A failure fails the
// run; a notice is informational and leaves the run clean. Nothing is swallowed:
// both are printed, in the order selection produced them. The target is quoted,
// so an empty or awkward name is still visibly the thing being reported on.
func (r *runner) diagnostics(diagnostics []targets.Diagnostic) {
	for _, diagnostic := range diagnostics {
		message := fmt.Sprintf("%q: %s", diagnostic.Target, report.Escape(diagnostic.Message))
		if diagnostic.Path != "" && diagnostic.Path != diagnostic.Target {
			message += " (at " + r.display(diagnostic.Path) + ")"
		}
		if diagnostic.Level == targets.LevelFailure {
			r.fail("gobigo: " + message)
			continue
		}
		r.write(r.stderr, "gobigo: note: "+message+"\n")
	}
}

// file loads, discovers, and analyzes one selected path and prints its section.
// Each step is independent, so a file that fails reports its own problem and the
// remaining files are still processed.
func (r *runner) file(path string) {
	display := r.display(path)

	snapshots, err := source.Load([]string{path})
	if err != nil {
		r.fail(display + ": could not load the file\n" + detail(err.Error()))
		return
	}
	if len(snapshots) != 1 {
		r.fail(display + ": could not load the file\n" + detail("no source snapshot was loaded"))
		return
	}

	file := syntax.Discover([]source.Snapshot{snapshots[0]})[0]
	if !file.Complete {
		// A partial parse fails this file: the parser recovered a tree whose shapes
		// and positions are not proof of anything, so no bound is reported for it.
		r.fail(display + ": does not parse completely, so no result is reported for it\n" +
			detail(parseDetail(file.Diagnostics)))
		return
	}

	result, err := analysis.Analyze(file)
	if err != nil {
		r.fail(display + ": could not be analyzed\n" + detail(err.Error()))
		return
	}
	r.section(display, file, result)
}

// section prints one file's report: its display path, then the results this
// command reports for it, then what its evidence could not establish.
func (r *runner) section(display string, file syntax.File, result analysis.Report) {
	if !r.write(r.stdout, display+"\n") {
		return
	}
	declared := 0
	for _, res := range result.Results {
		if res.Kind == analysis.TargetFunction {
			declared++
			r.result(res, 0)
			continue
		}
		if r.detail {
			r.result(res, scopeDepth(res.Target))
		}
	}
	if declared == 0 {
		r.write(r.stdout, "  no functions or methods declared\n")
	}
	r.limitations(file, result)
}

// result prints one result: what it is, where it is, and its bound. analyze
// reports the reason for an unsupported result and the condition a supported one
// rests on; explain adds the reason of every result and the evidence behind a
// supported bound. The strings these blocks print come from the source and the
// type checker, and block escapes every entry, so nothing here has to.
func (r *runner) result(res analysis.Result, depth int) {
	indent := strings.Repeat("  ", depth+1)
	cases := res.Cases()
	text := indent + entry(res, cases) + "\n"
	body := strings.Repeat("  ", depth+2)
	// A search states its two cases and no single bound, so its generic reason is not
	// printed beside them: it would repeat in prose what the block below renders, and
	// a second reason for one target says nothing the first did not.
	if cases == nil && (!res.Supported() || r.detail) {
		text += block(body, "", []string{r.reason(res)})
	}
	if size := timeSize(res); size != "" {
		text += block(body, "size", []string{size})
	}
	if res.Trips != nil {
		text += block(body, "body entries", []string{bodyEntries(res)})
	}
	if res.Halving != nil {
		text += block(body, "halving counts", []string{halvingCounts(res.Halving)})
	}
	if res.NestedRanges != nil && r.detail {
		text += block(body, "nested counts", []string{nestedCounts(res.NestedRanges)})
	}
	if res.Indexed != nil && r.detail {
		text += block(body, "indexed counts", []string{indexedCounts(res.Indexed)})
	}
	if res.Triangular != nil && r.detail {
		text += block(body, "triangular counts", triangularCounts(res.Triangular, res.Supported()))
		// The derivation connects those counts to the proved time beside them, so it
		// is stated only where both are, which is exactly the result the helper accepts.
		if derivation, ok := res.TriangularDerivation(); ok {
			text += block(body, "derivation", derivation)
		}
	}
	if measure := res.AmortizedMeasure(); measure != nil && r.detail {
		text += block(body, "amortized", amortizedLines(measure))
	}
	if cases != nil {
		text += block(body, "", searchCaseLines(cases))
		if r.detail {
			text += block(body, "case evidence", searchCaseEvidence(cases))
		}
	}
	if res.Cumulative != nil {
		text += block(body, "cumulative work", []string{cumulativeWork(res)})
	}
	if work := res.FirstMatchWork(); work != nil && r.detail {
		text += block(body, "statement counts", firstMatchLines(work))
	}
	if res.Supported() && r.detail {
		text += block(body, "because", res.Time.Evidence)
	}
	if res.Supported() && res.Time.Certainty == analysis.CertaintyConditional {
		text += block(body, "conditional on", res.Time.Assumptions)
	}
	// Explain shows the alternative separately from the original costs.
	if guidance := res.OptimizationAdvice(); guidance != nil && r.detail {
		text += block(body, "improvement", []string{guidance.Improvement})
		text += block(body, "trade-off", []string{guidance.Tradeoff})
		text += block(body, "prerequisites", []string{guidance.Prerequisites})
	}
	if res.Space != nil && res.Space.Supported() {
		text += r.space(res, body)
	}
	r.write(r.stdout, text)
}

// reason states the reason of one result. Explain replaces the generic diagnostic of an
// unsupported loop with the one accurate for a loop the rules counted but could not cost,
// because the counts the same result shows contradict the generic sentence.
func (r *runner) reason(res analysis.Result) string {
	if r.detail && res.Triangular != nil && !res.Supported() {
		return triangularReason
	}
	return res.Reason
}

// space renders the declaration's storage measures. A conditional proof whose
// declaration has an unknown time, as the frequency map does, states the size its
// measures are stated in and the condition they share from the proof itself rather
// than from a bound. The analysis names the one measure carrying
// that size, and the cumulative allocation label belongs to the rules that count
// allocation over a whole invocation.
//
// Where the declaration also carries a supported time bound, that bound states
// its own size above and, when it is conditional, the conditions it rests on.
// A measure stating this very size and these very conditions is the same claim
// twice over, so neither is restated here; a measure that states anything else
// says something the bound does not, and is printed.
func (r *runner) space(res analysis.Result, body string) string {
	space := res.Space
	// The time bound supplies the summary's only size for stack space.
	if space.Stack != nil && !analysis.StackTimeMatches(res.Time, space.Stack.Dimension) {
		return ""
	}
	measure := space.ConditionalMeasure()
	stated := sizeOf(res.Time, sizeScope(res.Kind))
	var text string
	if measure != nil {
		if size := sizeOf(*measure, sizeScope(res.Kind)); size != "" && size != stated {
			text += block(body, "size", []string{size})
		}
	}
	text += block(body, "additional space", []string{spaceLine(space.Additional)})
	text += block(body, "output space", []string{spaceLine(space.Output)})
	if space.Total != nil {
		text += block(body, "total space", []string{spaceLine(*space.Total)})
	}
	if space.Stack != nil {
		text += block(body, "stack space", []string{spaceLine(*space.Stack)})
	}
	if space.CumulativeAllocation != nil {
		text += block(body, "cumulative allocation", []string{spaceLine(*space.CumulativeAllocation)})
	}
	if r.detail {
		text += block(body, "space evidence", space.Evidence)
	}
	if measure != nil && !sharesConditions(res.Time, *measure) {
		text += block(body, "conditional on", measure.Assumptions)
	}
	return text
}

// sharesConditions reports whether a supported conditional time bound rests on
// the very conditions one storage measure does, so the block states that list
// once instead of twice for one declaration.
func sharesConditions(bound analysis.Bound, measure analysis.Bound) bool {
	return bound.Supported() && bound.Certainty == analysis.CertaintyConditional &&
		slices.Equal(bound.Assumptions, measure.Assumptions)
}

func spaceLine(measure analysis.Bound) string {
	return report.Bound(measure) + " per invocation"
}

// timeSize states the input size a supported bound grows in, with the scope that
// bound is measured over.
//
// A bound of Θ(1 + n) names a letter, and a letter on its own is not a size: the
// line says which parameter's length it is and what one unit of the bound is measured
// against, so no reported time claim leaves a reader to recover either fact from
// somewhere else. It is stated only for a bound that carries a dimension, which is
// exactly the set of bounds that grow with an input size; a Θ(1) bound grows in no
// input and names none.
func timeSize(res analysis.Result) string {
	return sizeOf(res.Time, sizeScope(res.Kind))
}

// sizeOf states one bound's input size beside the scope that bound is measured
// over, and returns nothing for a bound that carries no size.
//
// The two halves are stated together because neither is usable alone: a definition
// without a scope says what n is but not what one unit of the bound counts, and a
// scope without a definition says what is counted but not in whose length.
//
// A bound over two independent lengths states both of its sizes, because a letter
// on its own names neither of them. That is the pair of nested slice ranges, the sum
// of two sequential traversals, and the pair of the allocation lifetime proof alike.
// They are stated in the one field rather than two, so a bound of any of those shapes
// occupies the same place in the report.
func sizeOf(bound analysis.Bound, scope string) string {
	dimension := bound.Dimension
	if dimension.Symbol == "" || dimension.Definition == "" {
		return ""
	}
	definition := dimension.Definition
	if second := bound.InnerDimension.Definition; second != "" && hasSecondSize(bound.Growth) {
		definition += " and " + second
	}
	return definition + ", measured over " + scope
}

// Keep both size definitions together whenever a bound depends on two inputs.
func hasSecondSize(growth analysis.Growth) bool {
	return growth == analysis.GrowthNestedRanges ||
		growth == analysis.GrowthSequentialRanges ||
		growth == analysis.GrowthConditionalBuffer ||
		growth == analysis.GrowthProductAllocation
}

// sizeScope names the scope a bound is measured over, from the kind of target it
// belongs to. The scopes are the two internal/analysis documents, and a kind the
// renderer does not know is stated as unscoped rather than guessed at.
func sizeScope(kind analysis.TargetKind) string {
	switch kind {
	case analysis.TargetFunction, analysis.TargetClosure:
		return "one invocation of the declaration"
	case analysis.TargetStatement, analysis.TargetExpression:
		return "one execution of the target"
	default:
		return "the scope this analysis states for the target"
	}
}

// limitations states what this file's evidence could not establish. It is
// reported at the file it concerns, and it is what distinguishes an analysis that
// succeeded with limited evidence from one that failed.
func (r *runner) limitations(file syntax.File, result analysis.Report) {
	imports := importsOf(file)
	if len(imports) == 0 && !result.IllTyped {
		return
	}
	text := "  analyzed with limitations:\n"
	if len(imports) > 0 {
		text += block("    ", "imports were not loaded", imports)
	}
	if len(result.TypeErrors) > 0 {
		text += r.typeErrors(result.TypeErrors)
	}
	if r.packageMode && len(imports) > 0 && typeGap(result) {
		text += report.WrapUnder("    ", importCaveat) + "\n"
	}
	r.write(r.stdout, text)
}

// typeErrors states the problems the checker reported in one file. In isolated
// checking the checker can report a problem for code a file refers to but that is
// not available to it, so a large file — and a whole project — can carry thousands
// of them, and printing each one buries the summaries the command exists to give.
// The summary report therefore states the count and the first diagnostic as an
// example, and points at explain when more remain. explain reports every one, as
// it reports every other result.
//
// The count is the length of the checker's own list; nothing here parses or
// rewrites a diagnostic's prose, and the entries are printed as they were
// reported. The label says only that the checker reported problems: a problem can
// also come from code the file refers to but that is not available to it, so the
// report does not claim where each one sits.
func (r *runner) typeErrors(typeErrors []string) string {
	if r.detail {
		return block("    ", "type errors", typeErrors)
	}
	text := block("    ", fmt.Sprintf("%d %s reported", len(typeErrors), noun(len(typeErrors), "type error",
		"type errors")), []string{typeErrors[0]})
	if len(typeErrors) > 1 {
		text += report.Wrap("      ", "Use gobigo explain for the full list.") + "\n"
	}
	return text
}

// noun picks the singular or plural spelling of a countable noun from the count,
// so the report reads "1 type error" and "3 type errors" without deciding anything
// from the diagnostic's own wording.
func noun(count int, one, many string) string {
	if count == 1 {
		return one
	}
	return many
}

// searchHeading is what a search's own line states in place of a bound. The declaration
// proves none, and "unknown" beside a pair of proved cases would read as though neither
// case were proved.
const searchHeading = "two conditional cases"

const rangeSearchHeading = "two established cases"

// entry renders one result as its label, its physical position, and its bound.
// Every result the analysis reports carries the exact node it classifies, so the
// position is always the construct's own. The label names declarations by the
// names the source gave them, so it is escaped like the rest of the report.
//
// A result carrying two cases names them in the bound's place, because a
// case is not a bound of the declaration and the unknown this rendering would otherwise
// print is stated in the block below instead.
func entry(res analysis.Result, cases *analysis.SearchCases) string {
	start := res.Target.Range.Start
	position := fmt.Sprintf(", line %d", start.Line)
	if res.Kind != analysis.TargetFunction {
		position += fmt.Sprintf(":%d", start.Column)
	}
	heading := report.Escape(label(res)) + position + ": "
	if cases != nil {
		return heading + searchHeadingFor(cases)
	}
	return heading + report.Bound(res.Time)
}

// Only the range strategies establish both cases without a len assumption.
func searchHeadingFor(cases *analysis.SearchCases) string {
	if cases.Certainty == analysis.CertaintyEstablished {
		return rangeSearchHeading
	}
	return searchHeading
}

// bodyEntries states one range statement's established body count.
//
// The sentence states the count and what it counts against, and defines the size it
// is stated in, because "n body executions per values" reads as a cost claim and is
// not one: the size is the length the slice held when the loop was entered, a nil or
// empty slice gives zero, and no time follows from any of it. Only an established
// count is rendered — a loop the rules did not count carries no Trips at all, and its
// reason already says what is unsupported about it.
//
// The symbol both halves of the sentence use is the analysis's own, carried on the
// Dimension: it is n unless the source already uses n for the parameter itself, in
// which case it is m. Nothing here decides the symbol, and none of it reads a
// definition's text to recover one.
//
// The moment the size was taken is the scope's own. One count belongs to a single entry
// into the loop it counts, while the inner range of a proved pair is counted per outer
// iteration, and each says where its size was measured rather than naming an entry of
// its own here.
func bodyEntries(res analysis.Result) string {
	dimension := res.Trips.Dimension
	return fmt.Sprintf("exactly %s %s, where %s is the length the slice held at %s, and a nil or "+
		"empty slice gives zero", dimension.Symbol, res.Trips.Scope, dimension.Definition,
		entryMoment(res.Trips.Scope))
}

// entryMoment states when a body count's size was measured, from the scope that count is
// measured against. A count over a single entry into its own loop names that entry, and
// one the outer proof established for the inner range of a pair names the outer entry.
func entryMoment(scope string) string {
	if scope == analysis.NestedInnerScope {
		return "outer range entry"
	}
	return "range entry"
}

// halvingCounts states one recognized halving loop's two exact counts.
//
// Both counts are stated in one breath, because they are two facts about the same
// loop and the difference between them is the fact: the guard is evaluated once
// before every body entry and once more when it fails. The size is defined beside
// them and says when the value it is defined over was taken, because a statement
// before the loop may already have changed the parameter, and the definition itself
// clamps that entry value from below at one rather than restating it. N equals the
// entry value when it is at least one; for zero or negative inputs, N is one; and
// every input at or below one gives zero iterations and one guard evaluation.
// Neither count is a bound, and the sentence says so,
// because a frequency and a logarithmic time are different claims.
func halvingCounts(halving *analysis.Halving) string {
	dimension := halving.Dimension
	return fmt.Sprintf("exactly %s body executions and exactly %s condition evaluations %s, where %s is the "+
		"mathematical maximum of one and the value the integer parameter %s held at loop entry, which a "+
		"statement before the loop may already have changed, so a value at or below one enters the body zero "+
		"times and evaluates the condition once; neither count is a bound or a time claim",
		halving.Body, halving.Guards, halving.Scope, dimension.Definition, dimension.Name)
}

// nestedCounts distinguishes entering the inner loop from running its body.
func nestedCounts(nested *analysis.NestedRanges) string {
	outer := nested.Outer
	inner := nested.Inner
	return fmt.Sprintf("At outer entry %s and %s. The inner range at line %d is entered %s times %s. "+
		"Its body runs exactly %s times per entry and %s·%s times in total. "+
		"An empty outer slice gives zero inner entries. An empty inner slice gives %s entries "+
		"and zero body executions. These counts alone establish no time bound.",
		outer.Definition, inner.Definition, nested.InnerLine, outer.Symbol, nested.Scope,
		inner.Symbol, outer.Symbol, inner.Symbol, outer.Symbol)
}

// indexedCounts distinguishes guard evaluations per traversal from total body executions.
func indexedCounts(pair *analysis.IndexedPair) string {
	return fmt.Sprintf("Assuming built-in len, the outer loop runs %s iterations and checks its guard %s times. "+
		"Per outer iteration, the inner loop at line %d runs %s iterations and checks its guard %s times. "+
		"The body runs %s times in total. An empty outer slice skips all inner checks.",
		pair.OuterIterations, pair.OuterEvaluations, pair.InnerLine,
		pair.InnerIterations, pair.InnerEvaluations, pair.BodyExecutions)
}

// triangularCounts separates each traversal from totals over the pair.
//
// A result that carries the pair's proved time already states the size and the
// precondition once each in its own size and conditional-on blocks, so those two are
// named here only where they are absent, which is a loop the rules counted but could not
// cost. Nothing is stated twice inside one result either way.
func triangularCounts(pair *analysis.Triangular, withBound bool) []string {
	symbol, outer, inner := pair.Size.Symbol, pair.Outer, pair.Inner
	counts := []string{
		"outer loop: " + pair.OuterIterations + " body entries, " + pair.OuterEvaluations + " guard evaluations",
		"inner loop at line " + strconv.Itoa(pair.InnerLine) + ": index " + inner + " starts at " + outer + " + 1, entered " +
			pair.InnerEntries + " times",
		"measured " + pair.Scope + ", each " + outer + " with 0 ≤ " + outer + " < " + symbol + ": " + pair.InnerIterations +
			" inner iterations, " + pair.InnerEvaluations + " inner guard evaluations",
		"over the whole pair: " + pair.PairIterations + " inner iterations and as many comparisons",
		"over the whole pair: " + pair.PairEvaluations + " inner guard evaluations",
		"guarded increment: " + pair.IncrementLower + " to " + pair.IncrementUpper + ", decided by which values are equal",
		"no exact figure and no distribution over the values is claimed for it",
		"every figure is a count in the mathematical integers, never a Go int product",
	}
	if withBound {
		return counts
	}
	lines := append([]string{"size: " + pair.Size.Definition + ", the length every figure is stated in"}, counts...)
	for _, assumption := range pair.Assumptions {
		lines = append(lines, "assuming: "+assumption)
	}
	return lines
}

// amortizedLines states one justified amortized average: the operation it is taken over,
// the sequence it is taken over, the domain that sequence holds, the two figures the
// average comes from, and the facts behind them, one item per line.
//
// The operation and the sequence are stated first and every time, because the figure on
// its own is the one thing here that can be misread. It is an average over one named
// sequence of executions of one loop, and it says nothing about any single execution of
// it: one execution can run far more than the average and still leave the average where
// it is. The domain is stated before the summed figure it qualifies, so the inequality is
// never read as holding at a size the sequence does not hold for, and the size at which
// the sequence is empty is named as claiming no average. The per-execution time of that
// loop stays the unknown this same result reports.
func amortizedLines(measure *analysis.Amortized) []string {
	average := analysis.Bound{
		Kind:       measure.Kind,
		Expression: measure.Expression,
		Certainty:  measure.Certainty,
	}
	lines := []string{
		measure.Operation,
		"sequence: " + measure.Sequence,
		"the average is over that sequence only for " + measure.Parameter + " > 0. An invocation at " +
			measure.Parameter + " ≤ 0 performs no operation and claims no average",
		"successful iterations summed over the sequence: " + measure.SuccessfulIterations,
		"work summed over the sequence: " + measure.TotalWork + ", so the average per operation is " +
			report.Bound(average) + " (" + measure.Certainty.String() + ")",
	}
	return append(lines, measure.Evidence...)
}

// State the shared size and any assumptions once for both cases.
func searchCaseLines(cases *analysis.SearchCases) []string {
	lines := []string{
		caseLine(cases.Best, cases),
		caseLine(cases.Worst, cases),
		"size: " + cases.Size.Definition + ", measured " + cases.Scope,
	}
	for _, assumption := range cases.Assumptions {
		lines = append(lines, "assuming: "+assumption)
	}
	return lines
}

// caseLine renders one case as its bound and the brief explanation the analysis states
// behind it. The bound goes through the report's own renderer, so a figure is spelled the
// same way here as everywhere else in the report.
func caseLine(c analysis.SearchCase, cases *analysis.SearchCases) string {
	bound := analysis.Bound{
		Kind:       c.Kind,
		Growth:     c.Growth,
		Expression: c.Expression,
		Certainty:  cases.Certainty,
	}
	return c.Case + ": " + report.Bound(bound) + ", " + c.Reason
}

// searchCaseEvidence states the facts each case rests on, one clause per fact, each named
// with the case it establishes.
//
// The two cases are proved separately and rest on different facts, so the clauses are
// labelled rather than merged into one list. A case the record holds no evidence for
// states nothing, which the gate has already refused.
func searchCaseEvidence(cases *analysis.SearchCases) []string {
	var lines []string
	for _, c := range []analysis.SearchCase{cases.Best, cases.Worst} {
		for _, clause := range c.Evidence {
			lines = append(lines, c.Case+": "+clause)
		}
	}
	return lines
}

// cumulativeWork states one operation's cumulative work over one entry into the loop
// that holds it.
//
// Three facts are stated together and none of them stands for another: the growth the
// work adds up to, the exact number of times the operation runs, and what happens when
// the parameter starts at or below one. The operation's own Θ(1) is named too, because
// the cumulative figure is not a replacement for it — it is that cost taken over the
// count — and the loop is named by its own physical line, so the entry the figure is
// measured over is one a reader can find in the file. Nothing here says how often the
// enclosing declaration reaches the loop, which is a different question this analysis
// does not answer.
//
// The kind the record's loop is over decides which shape of sentence renders it, and
// where a loop's guard carries a record — a halving loop or a proved integer
// traversal — the target's own kind says whether the operation is the loop's statement
// or its condition expression. No rendered figure is matched to decide either.
func cumulativeWork(res analysis.Result) string {
	cumulative := res.Cumulative
	switch cumulative.Over {
	case analysis.CumulativeHalving:
		return halvingCumulativeWork(res.Target.Node, cumulative, res.Kind)
	case analysis.CumulativeNested:
		return nestedCumulativeWork(cumulative)
	case analysis.CumulativeInteger:
		return integerCumulativeWork(res.Kind, cumulative)
	}
	if cumulative.Over == analysis.CumulativeConditional {
		return conditionalBlockCumulativeWork(cumulative)
	}
	// The guarded increment is named by the one pair of typed fields that say it, a
	// range record whose relation is not tight. No other combination of fields reaches
	// that sentence, and no rendered figure is read to route it.
	if cumulative.Over == analysis.CumulativeRange && cumulative.Kind == analysis.BigO {
		return guardedIncrementCumulativeWork(cumulative)
	}
	return fmt.Sprintf("%s(%s) over %s, the range statement at line %d: this statement costs Θ(1) per execution "+
		"and executes exactly %s times per entry into that loop, where %s is the length the slice held at range "+
		"entry, so at a zero size it executes zero times and performs zero cumulative work",
		cumulative.Kind, cumulative.Expression, cumulative.Scope, cumulative.Loop, cumulative.Count,
		cumulative.Dimension.Definition)
}

// integerCumulativeWork counts one direct statement of a proved integer traversal, or
// — for a traversal written as a for statement — the loop's own condition expression.
//
// The count is the parameter's value clamped from below at zero, so a nonpositive
// limit performs no body work at all and the cumulative figure is zero. The loop is
// named by its own physical line, and the statement's own Θ(1) is named because the
// cumulative figure is that cost taken over the count, not a replacement for it. The
// guard is the one operation whose figure does not stop at a nonpositive limit: it is
// evaluated once before every body entry and once more when the loop ends, and the
// final failed test is part of that exact count.
func integerCumulativeWork(kind analysis.TargetKind, cumulative *analysis.Cumulative) string {
	if kind == analysis.TargetExpression {
		return integerGuardCumulativeWork(cumulative)
	}
	return fmt.Sprintf("%s(%s) over %s, the loop statement at line %d: this statement costs Θ(1) per "+
		"execution and executes exactly %s times per entry into that loop, where %s is the integer "+
		"parameter's value clamped from below at zero, so at a nonpositive limit it executes zero times "+
		"and performs zero cumulative work",
		cumulative.Kind, cumulative.Expression, cumulative.Scope, cumulative.Loop, cumulative.Count,
		cumulative.Dimension.Definition)
}

// integerGuardCumulativeWork counts one proved integer traversal's condition
// expression, the operation that runs once more than the body and once even when the
// body never runs. The count is the mathematical N + 1, so the sentence names the
// final failed test as part of it, and says what a nonpositive limit gives: one
// evaluation and no passes.
func integerGuardCumulativeWork(cumulative *analysis.Cumulative) string {
	return fmt.Sprintf("%s(%s) over %s, the loop statement at line %d: this comparison costs Θ(1) per "+
		"evaluation and runs exactly %s times per entry into that loop, including the final failed test, "+
		"where %s is the integer parameter's value clamped from below at zero, so at a nonpositive limit "+
		"the loop makes no passes and this comparison runs once",
		cumulative.Kind, cumulative.Expression, cumulative.Scope, cumulative.Loop, cumulative.Count,
		cumulative.Dimension.Definition)
}

// conditionalBlockCumulativeWork counts one comparison per element.
func conditionalBlockCumulativeWork(cumulative *analysis.Cumulative) string {
	return fmt.Sprintf("%s(%s) over %s at line %d. The condition runs exactly %s times, "+
		"once per element, where %s at range entry. Empty input gives zero evaluations.",
		cumulative.Kind, cumulative.Expression, cumulative.Scope, cumulative.Loop, cumulative.Count,
		cumulative.Dimension.Definition)
}

// guardedIncrementCumulativeWork reports a range of counts and an upper bound.
func guardedIncrementCumulativeWork(cumulative *analysis.Cumulative) string {
	return fmt.Sprintf("%s(%s) over %s at line %d. The increment runs %s times depending on "+
		"the values, where %s at range entry. Empty input gives zero increments.",
		cumulative.Kind, cumulative.Expression, cumulative.Scope, cumulative.Loop, cumulative.Count,
		cumulative.Dimension.Definition)
}

// nestedCumulativeWork separates the statement total from loop overhead.
func nestedCumulativeWork(cumulative *analysis.Cumulative) string {
	return fmt.Sprintf("%s(%s) over %s at line %d. At outer entry %s and %s. "+
		"This statement runs exactly %s times at Θ(1) per execution. "+
		"If either slice is empty it runs zero times. Outer setup still applies.",
		cumulative.Kind, cumulative.Expression, cumulative.Scope, cumulative.Loop,
		cumulative.Dimension.Definition, cumulative.InnerDimension.Definition, cumulative.Count)
}

// The guard runs once more than each body statement. At or below
// one, the initial comparison is the only operation that runs.
func halvingCumulativeWork(target ast.Node, cumulative *analysis.Cumulative,
	kind analysis.TargetKind) string {
	figure := cumulative.Kind.String() + "(" + cumulative.Expression + ")"
	dimension := cumulative.Dimension
	head := fmt.Sprintf("%s over %s at line %d, where %s at entry. ",
		figure, cumulative.Scope, cumulative.Loop, dimension.Definition)
	if kind == analysis.TargetExpression {
		return head + fmt.Sprintf("This comparison costs Θ(1) per evaluation and runs exactly %s times including "+
			"the final failed test. It runs once when %s starts at one or below.",
			cumulative.Count, dimension.Name)
	}
	operation := "assignment"
	if _, isIncrement := target.(*ast.IncDecStmt); isIncrement {
		operation = "increment"
	}
	return head + fmt.Sprintf("This %s costs Θ(1) per execution and runs exactly %s times. It does no work "+
		"when %s starts at one or below.", operation, cumulative.Count, dimension.Name)
}

// firstMatchLines states the conditional statement counts one counted statement of a
// proved first-match indexed scan carries, and only for explain. The skip form adds a
// record for its bare continue, so the guard's comparisons are labelled by the
// operator it tests and the continue is told apart from the match return by the
// statement it counts, not by the text of the counts.
func firstMatchLines(work *analysis.FirstMatchWork) []string {
	lines := []string{
		work.Certainty.String() + " counts per loop entry (one invocation)",
		"size: " + work.Size.Definition,
	}
	switch {
	case work.Iterations != "":
		lines = append(lines, "body entries: "+work.Iterations, "guard evaluations: "+work.Evaluations)
	case work.Executions != "":
		// The skip form states executions for both the bare continue and the match
		// return; only the continue counts the branch statement.
		which := "the match return"
		if work.Continues() {
			which = "the continue"
		}
		lines = append(lines, "executions: "+work.Executions,
			"cumulative work of "+which+": "+work.CumulativeTime)
	default:
		// The guard test states the comparisons; the skip form's guard tests !=.
		test := "equality"
		if work.Operator() == token.NEQ {
			test = "inequality"
		}
		lines = append(lines, test+" evaluations: "+work.Evaluations,
			"cumulative work of the comparison test: "+work.CumulativeTime)
	}
	for _, assumption := range work.Assumptions {
		lines = append(lines, "assuming: "+assumption)
	}
	return lines
}

// label names the construct a result describes. A declaration is named by its
// function name and receiver type, so two methods that share a name are told
// apart; every other target is named by its kind.
func label(res analysis.Result) string {
	if res.Kind != analysis.TargetFunction {
		return res.Kind.String()
	}
	decl, ok := res.Target.Node.(*ast.FuncDecl)
	if !ok {
		return "func " + res.Name
	}
	return signature(decl)
}

// signature renders a declaration as "func name" or "func (receiver type) name".
// The receiver's own name is not part of the signature: its type is what
// distinguishes one method from another with the same name.
func signature(decl *ast.FuncDecl) string {
	if decl.Recv == nil || len(decl.Recv.List) == 0 {
		return "func " + decl.Name.Name
	}
	return "func (" + receiver(decl.Recv.List[0].Type) + ") " + decl.Name.Name
}

// receiver renders a receiver type. A Go receiver's base type is defined in the
// method's own package, so a receiver is a type name, a pointer to one, or a
// generic instantiation of those — the set handled here. A shape this renderer
// does not know is reported as "receiver" rather than guessed at.
func receiver(expr ast.Expr) string {
	switch node := expr.(type) {
	case *ast.Ident:
		return node.Name
	case *ast.StarExpr:
		return "*" + receiver(node.X)
	case *ast.ParenExpr:
		return receiver(node.X)
	case *ast.IndexExpr:
		if base, ok := node.X.(*ast.Ident); ok {
			if arguments, ok := typeArguments([]ast.Expr{node.Index}); ok {
				return base.Name + "[" + arguments + "]"
			}
		}
	case *ast.IndexListExpr:
		if base, ok := node.X.(*ast.Ident); ok {
			if arguments, ok := typeArguments(node.Indices); ok {
				return base.Name + "[" + arguments + "]"
			}
		}
	}
	return "receiver"
}

// typeArguments renders the type arguments of a generic receiver, reporting
// whether every one of them is a plain name.
func typeArguments(arguments []ast.Expr) (string, bool) {
	names := make([]string, 0, len(arguments))
	for _, argument := range arguments {
		ident, ok := argument.(*ast.Ident)
		if !ok {
			return "", false
		}
		names = append(names, ident.Name)
	}
	return strings.Join(names, ", "), true
}

// scopeDepth returns how many function scopes enclose a target: zero for a
// declaration, one for a statement inside it or for a function literal declared
// in it, and one more for each scope a target is nested in. Indenting by it is
// what shows a closure's results in the closure's own scope rather than as
// sequential statements of the function around it.
func scopeDepth(target *syntax.Node) int {
	depth := 0
	for node := target.Parent; node != nil; node = node.Parent {
		switch node.Node.(type) {
		case *ast.FuncDecl, *ast.FuncLit:
			depth++
		}
	}
	return depth
}

// importsOf returns the import paths a file declares, which are exactly the
// imports the isolated analysis did not load. A path is source text, so it is
// reported through a block, which escapes it.
func importsOf(file syntax.File) []string {
	root, ok := firstFile(file)
	if !ok {
		return nil
	}
	declared := make([]string, 0, len(root.Imports))
	for _, spec := range root.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			// The parser always produces a well-formed literal; the literal itself
			// is the honest fallback.
			path = spec.Path.Value
		}
		declared = append(declared, path)
	}
	return declared
}

// firstFile returns the file's own syntax node from its discovery result.
func firstFile(file syntax.File) (*ast.File, bool) {
	if len(file.Nodes) == 0 || file.Nodes[0] == nil {
		return nil, false
	}
	root, ok := file.Nodes[0].Node.(*ast.File)
	return root, ok && root != nil
}

// parseDetail renders the parser's diagnostics with the physical position each
// names, in the order they were reported.
func parseDetail(diagnostics []syntax.Diagnostic) string {
	parts := make([]string, 0, len(diagnostics))
	for _, diagnostic := range diagnostics {
		if diagnostic.Position.Valid() {
			parts = append(parts, fmt.Sprintf("line %d, column %d: %s",
				diagnostic.Position.Line, diagnostic.Position.Column, diagnostic.Message))
			continue
		}
		parts = append(parts, diagnostic.Message)
	}
	return strings.Join(parts, "; ")
}

// detail indents the underlying explanation of a failure beneath its lead line.
// The explanation is whatever the loader, the parser, or the analyzer returned,
// which can quote source text or a path, so it is escaped before it is wrapped.
// This runs on every failure path, including the ones that happen while loading.
func detail(text string) string {
	wrapped := report.Wrap("    ", report.Escape(text))
	if wrapped == "" {
		return ""
	}
	return wrapped + "\n"
}

// block renders a labelled, wrapped block. One labelled entry stays a single
// item whose continuation aligns under its text; several entries follow a label
// of their own, each on its own wrapped line beneath it, so one label is never
// repeated per entry. An empty label marks an unlabelled block.
//
// Every entry is escaped here, once, on the way out. This is the block a report's
// source- and checker-supplied text passes through — a reason, an evidence list,
// an assumption, an import path, a type diagnostic — so escaping it here is what
// keeps a control character in any of them from reaching a terminal as a control
// sequence. Escaping is idempotent, so text that is already safe passes through
// unchanged and nothing is escaped twice.
func block(indent, label string, entries []string) string {
	if len(entries) == 0 {
		return ""
	}
	var out strings.Builder
	if label == "" {
		for _, entry := range entries {
			out.WriteString(report.Wrap(indent, report.Escape(entry)))
			out.WriteString("\n")
		}
		return out.String()
	}
	if len(entries) == 1 {
		return report.WrapUnder(indent+label+": ", report.Escape(entries[0])) + "\n"
	}
	out.WriteString(indent + label + ":\n")
	for _, entry := range entries {
		out.WriteString(report.Wrap(indent+"    ", report.Escape(entry)))
		out.WriteString("\n")
	}
	return out.String()
}
