package main

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/annotationplan"
	"github.com/hirebrianm/gobigo/internal/report"
	"github.com/hirebrianm/gobigo/internal/syntax"
	"github.com/hirebrianm/gobigo/internal/targets"
	"github.com/hirebrianm/gobigo/internal/workflow"
	"github.com/hirebrianm/gobigo/internal/writeback"
)

// runMutation implements annotate and strip. The two commands share argument
// validation and terminal rendering, but each invokes its workflow function
// exactly once. Annotate supplies a provider that calls annotationplan.Plan on
// the clean snapshot and keeps the bounded summary data the terminal renders;
// Strip performs no analysis.
func runMutation(command string, args []string, stdout, stderr io.Writer) int {
	options, help, problem := parseMutationArgs(command, args)
	if problem != "" {
		failWriter(stderr, "gobigo: "+command+": "+problem)
		return exitFailure
	}
	if help {
		return printText(stdout, mutationUsage(command))
	}

	origin, err := targets.NewDisplayBase(base)
	if err != nil {
		failWriter(stderr, "gobigo: "+command+": cannot resolve the current directory: "+report.Escape(err.Error()))
		return exitFailure
	}

	renderer := mutationRenderer{
		runner:  runner{stdout: stdout, stderr: stderr, origin: origin},
		command: command,
		dryRun:  options.dryRun,
		detail:  options.detail,
		plans:   map[string]annotationRecord{},
	}
	var result workflow.Report
	if command == "annotate" {
		result, err = workflow.Annotate(base, options.targets, options.dryRun, renderer.plan)
	} else {
		result, err = workflow.Strip(base, options.targets, options.dryRun)
	}
	if err != nil {
		failWriter(stderr, "gobigo: "+command+": "+report.Escape(err.Error()))
		return exitFailure
	}
	if options.dryRun {
		renderer.writeDiffs(result)
	}
	renderer.report(result)
	if result.Failed() || renderer.failed {
		return exitFailure
	}
	return exitSuccess
}

type mutationOptions struct {
	targets []string
	dryRun  bool
	detail  annotationplan.Detail
}

// parseMutationArgs validates a complete annotate or strip invocation before any
// file is selected, loaded, analyzed, or written. Options may precede or follow
// targets until --; every argument after -- is a target. Unknown flags are never
// filenames. The parser accepts the exact spelling of every supported option and
// refuses repeated, empty, missing, malformed, or command-incompatible options.
func parseMutationArgs(command string, args []string) (options mutationOptions, help bool, problem string) {
	options.detail = annotationplan.Statements
	afterSeparator := false
	detailSeen := false
	dryRunSeen := false

	for index := 0; index < len(args); index++ {
		arg := args[index]
		switch {
		case afterSeparator:
			if arg == "" {
				return mutationOptions{}, false, "empty target is not valid"
			}
			options.targets = append(options.targets, arg)
		case arg == "--":
			afterSeparator = true
		case arg == "-h" || arg == "--help":
			help = true
		case arg == "":
			return mutationOptions{}, false, "empty target is not valid"
		case arg == "--dry-run":
			if dryRunSeen {
				return mutationOptions{}, false, "repeated --dry-run option"
			}
			dryRunSeen = true
			options.dryRun = true
		case strings.HasPrefix(arg, "--dry-run="):
			return mutationOptions{}, false, "malformed --dry-run option; use --dry-run without a value"
		case arg == "--detail" || strings.HasPrefix(arg, "--detail="):
			if command == "strip" {
				return mutationOptions{}, false, "strip does not accept --detail"
			}
			if detailSeen {
				return mutationOptions{}, false, "repeated or conflicting --detail option"
			}
			value := strings.TrimPrefix(arg, "--detail=")
			if arg == "--detail" {
				if index+1 >= len(args) || strings.HasPrefix(args[index+1], "-") {
					return mutationOptions{}, false, "missing value for --detail"
				}
				index++
				value = args[index]
			}
			detail, ok := detailLevel(value)
			if !ok {
				return mutationOptions{}, false, fmt.Sprintf("unrecognized annotation detail level %q; the implemented levels are %s, %s, %s (the default), %s, and %s",
					value, annotationplan.Summary, annotationplan.Blocks, annotationplan.Statements,
					annotationplan.Expressions, annotationplan.Educational)
			}
			detailSeen = true
			options.detail = detail
		case len(arg) > 1 && arg[0] == '-':
			return mutationOptions{}, false, fmt.Sprintf("unknown flag %q; use -- before a name that begins with %q", arg, "-")
		default:
			options.targets = append(options.targets, arg)
		}
	}
	if !help && len(options.targets) == 0 {
		return mutationOptions{}, help, "no targets specified; name a Go file, a directory, or a recursive pattern"
	}
	return options, help, ""
}

func detailLevel(value string) (annotationplan.Detail, bool) {
	switch annotationplan.Detail(value) {
	case annotationplan.Summary, annotationplan.Blocks, annotationplan.Statements,
		annotationplan.Expressions, annotationplan.Educational:
		return annotationplan.Detail(value), true
	default:
		return "", false
	}
}

func mutationUsage(command string) string {
	flags := "Flags:\n  --dry-run             Preview the planned changes without writing any file.\n"
	// Every example names the executable as it is invoked, so it can be copied and
	// run as shown rather than read as a fragment of a command line.
	examples := "  gobigo " + command + " --dry-run demo.go\n"
	if command == "annotate" {
		flags += "  --detail=LEVEL        Annotate at summary, blocks, statements (default), expressions,\n"
		flags += "                       or educational detail. --detail LEVEL is also accepted.\n"
		examples += "  gobigo " + command + " --detail=statements demo.go\n"
	}
	return fmt.Sprintf(`gobigo %s [options] [--] TARGET...

%s

Targets may appear before or after options until --. Every argument after -- is
a target, including one that begins with "-". Unknown flags are errors, never
filenames. Standalone Go files work without a module or Git repository; symbolic
links are reported and skipped, never followed.

%s
Examples:
%s
The command selects the targets once, loads and processes each selected file
independently, and never edits go.mod, go.sum, dependencies, or out-of-scope files.

Output:
  dry run: stdout contains only the concatenated unified diffs; the model note,
           summaries, notices, diagnostics, warnings, and skips go to stderr.
  real run: stdout is unused; the same human-readable status stream is stderr.

Exit status:
  0  completed, including explained policy skips and a no-op preview
  1  invalid arguments, target, load, parse, plan, provider, publication, or
     output failure; a failed output cannot undo earlier per-file writes
`, command, mutationDescription(command), flags, examples)
}

func mutationDescription(command string) string {
	if command == "annotate" {
		return `Annotate selected Go files with time bounds, loop counts and cumulative
work where supported. Function summaries include proved storage measures.
For a slice sum these include total logical space. For a slice clone, the
summary includes the size, three conditional storage measures and both
assumptions. For a frequency map, the summary includes the size, two
conditional storage measures and both assumptions. For an allocation
lifetime, the summary includes both sizes, three conditional storage
measures and both assumptions. These summaries model logical storage and
make no physical memory or garbage-collection prediction. Unknown time
bounds include a reason.
Conditional bounds retain their assumptions. Each file is analyzed in isolation.
Running annotate again refreshes existing annotations. Annotation changes
source positions, so debugger and profiler line attribution may move.`
	}
	return `Remove only validated GoBigO-owned annotation units from the selected Go files.
Strip performs no analysis and reports no bound. Malformed or protected regions are
reported and preserved; near-miss comments are never owned or removed.`
}

// annotationRecord is the small per-file copy of a plan's terminal data. It holds
// counts and the positions and reasons a bounded summary needs — no syntax tree,
// request, whole-file content, and no per-result list is retained after the
// provider callback returns.
type annotationRecord struct {
	established int
	conditional int
	unknown     int
	// unknownExamples holds at most maxUnknownExamples distinct unknown reasons,
	// each with the one result position it was first seen at.
	unknownExamples []reasonExample
	// assumptions holds every distinct assumption with its positions, which is what
	// a conditional bound rests on.
	assumptions []reasonGroup
	// importCount is how many imports the file declares, none of which this
	// analysis loads.
	importCount int
	// modeledOperation reports that the analysis classified one operation of an
	// unloaded import through a rule that models it by name, which narrows the
	// claim that every operation depending on an import is unknown.
	modeledOperation bool
	// typeErrors is the checker's own diagnostic list, summarized like analyze
	// summarizes it rather than repeated per file.
	typeErrors []string
	// omissions are the pieces of expression detail this level could not carry,
	// each with its own position and reason.
	omissions []reasonGroup
}

// reasonExample is one reason at the one position it was first seen at. The
// unknown summary names examples, not every result, so it keeps a single
// position per reason instead of a position list.
type reasonExample struct {
	line   int
	reason string
}

// maxUnknownExamples bounds how many distinct unknown reasons one file's summary
// names. A large file carries a distinct unsupported construct on nearly every
// line, and naming every one of them is the boilerplate the summary exists to
// avoid: the counts and these examples answer the question, and explain carries
// the full list.
const maxUnknownExamples = 2

// plan analyzes one clean snapshot, returns its annotation requests, and keeps
// only the bounded summary data the report renders. No result list, limitation
// list, syntax tree, or whole-file content outlives the callback.
func (r *mutationRenderer) plan(clean syntax.File) ([]annotate.Request, error) {
	plan, err := annotationplan.Plan(clean, r.detail)
	if err != nil {
		return nil, err
	}
	r.plans[clean.Path] = analyzeRecord(plan, importsOf(clean))
	return plan.Requests, nil
}

// analyzeRecord reduces one plan to what the report prints, in a single pass over
// the results. The counts are exact and come from each result's own certainty.
// The unknown examples are collected while traversing and stop at
// maxUnknownExamples, so a long file costs one pass and holds no list of every
// unsupported result: the count states the total and the remainder states what the
// examples did not name. Conditional assumptions are never capped, because they
// are what a conditional bound rests on and the list is one entry per distinct
// assumption.
func analyzeRecord(plan annotationplan.PlanResult, imports []string) annotationRecord {
	record := annotationRecord{
		importCount:      len(imports),
		modeledOperation: plan.Report.ModeledOperation,
		typeErrors:       append([]string(nil), plan.Report.TypeErrors...),
	}
	examples := newReasonExamples(maxUnknownExamples)
	assumptions := newReasonCollector()
	for _, result := range plan.Report.Results {
		line := result.Target.Range.Start.Line
		switch result.Time.Certainty {
		case analysis.CertaintyUnknown:
			record.unknown++
			// An unsupported result has no bound, so its Reason is why nothing was
			// established; a supported result's reason is its evidence, which the
			// unknown summary has no business naming.
			if !result.Supported() {
				examples.add(line, result.Reason)
			}
		case analysis.CertaintyConditional:
			record.conditional++
			for _, assumption := range result.Time.Assumptions {
				assumptions.add(line, assumption)
			}
		default:
			record.established++
		}
	}
	record.unknownExamples = examples.values
	record.assumptions = assumptions.groups()
	omissions := newReasonCollector()
	for _, omission := range plan.Omissions {
		omissions.add(omission.Position.Line, omission.Reason)
	}
	record.omissions = omissions.groups()
	return record
}

// reasonExamples keeps the first cap distinct reasons a traversal reports, each at
// the one position it was first seen at. A large file carries a distinct
// unsupported construct on nearly every line, so collecting every one of them is
// what the bounded summary exists to avoid: the pass costs one lookup per reason
// and holds only the examples the report prints.
type reasonExamples struct {
	limit  int
	seen   map[string]bool
	values []reasonExample
}

func newReasonExamples(limit int) *reasonExamples {
	return &reasonExamples{limit: limit, seen: map[string]bool{}}
}

// add records one reason at one line. A reason already held, or any reason
// arriving once the examples are full, returns before marking the reason, so
// neither the examples nor the seen set grows past the limit.
func (e *reasonExamples) add(line int, reason string) {
	if len(e.values) >= e.limit || e.seen[reason] {
		return
	}
	e.seen[reason] = true
	e.values = append(e.values, reasonExample{line: line, reason: reason})
}

type mutationRenderer struct {
	runner
	command string
	dryRun  bool
	detail  annotationplan.Detail
	plans   map[string]annotationRecord
}

func (r *mutationRenderer) writeDiffs(result workflow.Report) {
	for _, file := range result.Files {
		if len(file.Diff) == 0 || r.failed {
			continue
		}
		r.write(r.stdout, string(file.Diff))
	}
}

// report prints the whole run's status. The single-file model it rests on is
// stated once per invocation, on stderr like every other part of a write command's
// status, rather than repeated at each file.
func (r *mutationRenderer) report(result workflow.Report) {
	r.diagnostics(result.Diagnostics)
	if r.command == "annotate" {
		r.note(r.stderr)
	}
	for _, file := range result.Files {
		r.file(file, r.plans[file.Physical])
	}
}

func (r *mutationRenderer) file(file workflow.FileResult, record annotationRecord) {
	display := r.display(file.Physical)
	outcome := "unchanged"
	switch {
	case file.Err != nil:
		outcome = "failed"
	case file.Changed:
		if r.dryRun {
			outcome = "would change"
		} else {
			outcome = "changed"
		}
	case r.command == "strip" && file.Reason != "":
		outcome = "skipped"
	case file.Reason != "" && len(file.Skips) == 0:
		outcome = "skipped"
	}

	if file.Err != nil && errors.Is(file.Err, writeback.ErrConflict) {
		outcome = "conflict"
	}
	r.write(r.stderr, display+": "+outcome+"\n")
	// The reason line explains the outcome. A per-file error is rendered once: its
	// lead is the same statement of what failed the file, and printing both the
	// reason and the error says the same thing twice.
	if file.Reason != "" {
		r.write(r.stderr, block("  ", "reason", []string{file.Reason}))
	}
	r.ownership(file.Findings)
	r.parseDiagnostics(file.Parse)
	r.positioned("placement skips", "request", "requests", fileSkipGroups(file.Skips))
	if r.command == "annotate" {
		r.analysis(record, file)
		r.positioned("expression omissions", "expression", "expressions", record.omissions)
		if file.Changed {
			r.write(r.stderr, report.WrapUnder("  ", "warning: annotation can shift source positions; debugger breakpoints, runtime.Caller, panic traces, profiler attribution, and coverage line numbers may move"+
				" (net line-count change: "+shift(file.LineShift)+")")+"\n")
		}
	}
	if file.HardLinked {
		r.write(r.stderr, report.WrapUnder("  ", "warning: the file published over had several names; the rename replaces this directory entry only, so the other names are still hard-linked to the previous contents")+"\n")
	}
	if file.Err != nil && !reportedByParseDiagnostics(file) {
		// detail escapes the error, so it is not escaped here as well.
		r.write(r.stderr, detail(file.Err.Error()))
	}
}

// reportedByParseDiagnostics reports whether the positioned parser diagnostics
// printed above are already the whole story of this file's failure. The workflow
// stops at the parser and raises an error that restates those diagnostics without
// a position, so with them present the error adds nothing and is suppressed. The
// decision reads the diagnostics themselves, never any wording in the reason or in
// the error, so rewording either cannot change what is printed; a file that failed
// for any other reason keeps its error.
func reportedByParseDiagnostics(file workflow.FileResult) bool {
	return len(file.Parse) > 0 && file.Err != nil
}

func (r *mutationRenderer) ownership(findings []annotate.Finding) {
	if len(findings) == 0 {
		return
	}
	var ownedLines []int
	groups := map[ownershipKey]*reasonGroup{}
	for _, finding := range findings {
		if finding.Class == annotate.ClassOwned {
			ownedLines = append(ownedLines, finding.Position.Line)
			continue
		}
		// A malformed region or a near-miss is reported line by line with the
		// message that applies to it, so nothing is capped. Findings that share a
		// class and a message are grouped, because the same rule fired on several
		// lines and one entry with every position says that once instead of
		// repeating the text. Keying by class and message collects the groups in one
		// pass, and the lines a group holds are appended in source order without a
		// search for the line already seen.
		key := ownershipKey{class: finding.Class, message: finding.Message}
		group, seen := groups[key]
		if !seen {
			group = &reasonGroup{reason: finding.Message}
			groups[key] = group
		}
		group.lines = append(group.lines, finding.Position.Line)
	}
	parts := make([]string, 0, 3)
	if len(ownedLines) > 0 {
		parts = append(parts, fmt.Sprintf("%d owned at %s", len(ownedLines), lines(ownedLines)))
	}
	for _, grouped := range ownershipGroups(groups) {
		parts = append(parts, fmt.Sprintf("%s at %s: %s", grouped.class,
			linesReason(grouped.reasonGroup), report.Escape(grouped.reason)))
	}
	r.write(r.stderr, report.WrapUnder("  ", "ownership: "+strings.Join(parts, "; "))+"\n")
}

// ownershipKey is the class and message a group of ownership findings is keyed by.
type ownershipKey struct {
	class   annotate.Class
	message string
}

// ownershipGroup is one class, one message, and every line carrying both.
type ownershipGroup struct {
	class annotate.Class
	reasonGroup
}

// ownershipGroups renders the collected findings as entries ordered by class and
// then by the first line each group carries, so a file's malformed and near-miss
// findings read in the order the source holds them. Nothing is dropped: every
// group keeps every line that belongs to it.
func ownershipGroups(groups map[ownershipKey]*reasonGroup) []ownershipGroup {
	entries := make([]ownershipGroup, 0, len(groups))
	for key, group := range groups {
		entries = append(entries, ownershipGroup{class: key.class, reasonGroup: *group})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].class != entries[j].class {
			return entries[i].class < entries[j].class
		}
		if entries[i].lines[0] != entries[j].lines[0] {
			return entries[i].lines[0] < entries[j].lines[0]
		}
		return entries[i].reason < entries[j].reason
	})
	return entries
}

func (r *mutationRenderer) parseDiagnostics(diagnostics []syntax.Diagnostic) {
	if len(diagnostics) == 0 {
		return
	}
	messages := make([]string, 0, len(diagnostics))
	for _, diagnostic := range diagnostics {
		if diagnostic.Position.Valid() {
			messages = append(messages, fmt.Sprintf("line %d, column %d: %s",
				diagnostic.Position.Line, diagnostic.Position.Column, report.Escape(diagnostic.Message)))
			continue
		}
		messages = append(messages, report.Escape(diagnostic.Message))
	}
	r.write(r.stderr, report.WrapUnder("  ", "parse errors: "+strings.Join(messages, "; "))+"\n")
}

// positioned reports one entry per distinct reason, each naming its deduplicated
// positions and its reason once. A safety skip, an omission, a placement refusal,
// or a conditional assumption is never capped: each entry says why something was
// not done or what a bound rests on, and every one of them is safety information.
// Only the unknown summary is bounded, and it reports the count it withholds.
func (r *mutationRenderer) positioned(label, one, many string, groups []reasonGroup) {
	for _, group := range groups {
		r.write(r.stderr, report.WrapUnder("  ", fmt.Sprintf("%s: %s at %s: %s",
			label, noun(group.count(), one, many), linesReason(group), report.Escape(group.reason)))+"\n")
	}
}

// analysis reports what the isolated analysis established for the file and what it
// could not. The counts are exact and come from each result's own certainty. Only
// the unknown examples are bounded, to maxUnknownExamples of them: a large file
// carries a distinct unsupported construct on nearly every line, and naming every
// one of them is the boilerplate that buries the summary. The count, the examples,
// and the pointer to explain carry the same information as the full list without
// repeating it per file.
func (r *mutationRenderer) analysis(record annotationRecord, file workflow.FileResult) {
	if record.established == 0 && record.conditional == 0 && record.unknown == 0 && record.importCount == 0 {
		return
	}
	summary := fmt.Sprintf("analysis: %d established, %d conditional, %d unknown",
		record.established, record.conditional, record.unknown)
	r.write(r.stderr, report.WrapUnder("  ", summary)+"\n")
	printed := len(record.unknownExamples)
	for _, example := range record.unknownExamples {
		r.write(r.stderr, report.WrapUnder("  ", fmt.Sprintf(
			"unknown result at %s: %s", lineText(example.line), report.Escape(example.reason)))+"\n")
	}
	if remaining := record.unknown - printed; remaining > 0 {
		r.write(r.stderr, report.WrapUnder("  ", fmt.Sprintf(
			"%d more unknown %s not listed; use gobigo explain for the full list",
			remaining, noun(remaining, "result", "results")))+"\n")
	}
	r.positioned("conditional assumptions", "1 assumption", "assumptions", record.assumptions)
	if record.importCount > 0 {
		r.write(r.stderr, report.WrapUnder("  ", fmt.Sprintf(
			"imports were not loaded: %d %s; %s",
			record.importCount, noun(record.importCount, "import", "imports"),
			importDependents(record.modeledOperation)))+"\n")
	}
	if len(record.typeErrors) > 0 {
		text := fmt.Sprintf("%d type %s reported; first: %s", len(record.typeErrors),
			noun(len(record.typeErrors), "error", "errors"), report.Escape(record.typeErrors[0]))
		if len(record.typeErrors) > 1 {
			text += "; use gobigo explain for the full list"
		}
		r.write(r.stderr, report.WrapUnder("  ", text)+"\n")
	}
	if hadOwnedOriginal(file.Findings) {
		r.write(r.stderr, "  note: analysis and placement positions refer to the clean, annotation-free snapshot\n")
	}
}

// fileSkipGroups groups the placement skips by identical reason, so the skips one
// rule declined are named once with their positions. Every skip stays listed: a
// skip says why a request was not placed, and nothing here is capped.
func fileSkipGroups(skips []workflow.Skip) []reasonGroup {
	collector := newReasonCollector()
	for _, skip := range skips {
		collector.add(skip.Line, skip.Reason)
	}
	return collector.groups()
}

// reasonGroup is one distinct reason and every line that carries it.
type reasonGroup struct {
	reason string
	lines  []int
}

// count is how many results this reason was recorded for.
func (g reasonGroup) count() int { return len(g.lines) }

// reasonCollector groups positioned reasons by identical text. It keeps the order
// the reasons were reported in and appends each position to the group it belongs
// to, so grouping costs one pass and one map lookup per reason rather than a
// search through the groups already collected.
type reasonCollector struct {
	keys     []string
	byReason map[string]*reasonGroup
}

func newReasonCollector() *reasonCollector {
	return &reasonCollector{byReason: map[string]*reasonGroup{}}
}

// add records one reason at one line.
func (c *reasonCollector) add(line int, reason string) {
	group, seen := c.byReason[reason]
	if !seen {
		group = &reasonGroup{reason: reason}
		c.byReason[reason] = group
		c.keys = append(c.keys, reason)
	}
	group.lines = append(group.lines, line)
}

// groups returns the collected groups in the order their reasons were first seen.
func (c *reasonCollector) groups() []reasonGroup {
	groups := make([]reasonGroup, 0, len(c.keys))
	for _, key := range c.keys {
		groups = append(groups, *c.byReason[key])
	}
	return groups
}

// linesReason renders a group's lines, ascending and deduplicated, so the list
// reads as positions rather than as the order the analysis happened to visit them.
func linesReason(group reasonGroup) string {
	lines := append([]int(nil), group.lines...)
	sort.Ints(lines)
	values := make([]string, 0, len(lines))
	// Lines are sorted, so one comparison with the previous value drops every
	// repeat. The sentinel is below every line number, including the zero of a
	// position the source never established, so no line is dropped by accident.
	previous := -1
	for _, line := range lines {
		if line == previous {
			continue
		}
		previous = line
		values = append(values, lineText(line))
	}
	return strings.Join(values, ", ")
}

// lines renders the owned-line positions in the order they were reported. A run
// of three or more consecutive positive lines collapses into one inclusive
// "lines a-b" range; every other position reads as it always has. A gap, a
// repeat, an unavailable position or a line that is not the next one breaks the
// run, so a range never bridges positions that are not consecutive.
func lines(positions []int) string {
	parts := make([]string, 0, len(positions))
	runStart := 0
	for index := 1; index <= len(positions); index++ {
		if index < len(positions) && positions[index-1] > 0 && positions[index] == positions[index-1]+1 {
			continue
		}
		if index-runStart >= 3 {
			parts = append(parts, fmt.Sprintf("lines %d-%d", positions[runStart], positions[index-1]))
		} else {
			for _, line := range positions[runStart:index] {
				parts = append(parts, lineText(line))
			}
		}
		runStart = index
	}
	return strings.Join(parts, ", ")
}

// lineText renders one physical line as a position label. A result whose range
// carries no line says so rather than printing a position that was never found.
func lineText(line int) string {
	if line > 0 {
		return fmt.Sprintf("line %d", line)
	}
	return "position unavailable"
}

func hadOwnedOriginal(findings []annotate.Finding) bool {
	for _, finding := range findings {
		if finding.Class == annotate.ClassOwned {
			return true
		}
	}
	return false
}

func shift(count int) string {
	if count > 0 {
		return fmt.Sprintf("+%d %s", count, noun(count, "line", "lines"))
	}
	if count < 0 {
		return fmt.Sprintf("%d %s", count, noun(-count, "line", "lines"))
	}
	return "0 lines"
}

func failWriter(stderr io.Writer, message string) {
	_, _ = fmt.Fprintln(stderr, message)
}
