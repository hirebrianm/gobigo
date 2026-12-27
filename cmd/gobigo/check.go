package main

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"io"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/checkreport"
	"github.com/hirebrianm/gobigo/internal/complexityqa"
	"github.com/hirebrianm/gobigo/internal/exemption"
	"github.com/hirebrianm/gobigo/internal/report"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
	"github.com/hirebrianm/gobigo/internal/targets"
)

// The exit statuses a check reports for its two outcomes that are not a pass.
// A pass is exitSuccess, the same zero every other command reports for success,
// and usage, target, load, parse, analysis, and output failures keep exitFailure
// and outrank every outcome, so a run that failed is never reported as one.
const (
	checkNeedsImprovement = 2
	checkInconclusive     = 3
)

// budgetOption names the flag that selects the constant-time budget. It is the
// only budget this release evaluates.
const budgetOption = "--max-time"

// budgetFlagPrefix is the spelling of the budget flag that carries a value.
const budgetFlagPrefix = "--max-time="

const jsonOption = "--json"

// budgetLimit is the upper limit the supported budget states. It is not a flag
// value: the flag takes the ASCII token budgetToken, and Θ(1) is the measured tight
// bound the analysis reports for a constant-time declaration, which is the bound
// that token evaluates against this limit.
const budgetLimit = "O(1)"

// budgetToken is the only accepted value of --max-time. It is an ASCII token and
// not a mathematical expression, so a shell never has to quote a non-ASCII
// character to select the one supported budget.
const budgetToken = complexityqa.BudgetTokenConstant

// checkNote states what a check evaluates, once per invocation, on the stream
// the command reports findings on.
const checkNote = "check evaluates the named functions and methods against the budget you select and reports " +
	"the time bound per invocation of each. Files are checked in isolation, so a declaration whose bound the " +
	"analysis could not establish stays inconclusive."

// noBudgetNote is what a run with no budget selected says: no policy was chosen,
// so nothing is evaluated and nothing can be certified.
const noBudgetNote = "no budget selected; this release evaluates a constant time budget only. Use " +
	budgetOption + "=" + budgetToken + " to evaluate against it."

// runCheck implements check. It selects once, loads each selected file read-only,
// discovers its syntax, analyzes it, and evaluates the declarations it found
// against the selected budget. The comparison is internal/complexityqa's; this
// file only gathers the declarations, hands them over, and renders the outcome.
// Nothing is written, built, executed, or resolved, and no source file is read
// through a write workflow.
func runCheck(args []string, stdout, stderr io.Writer) int {
	rest, packageMode, problem := takePackageFlag(args)
	if problem != "" {
		failWriter(stderr, "gobigo: check: "+problem)
		return exitFailure
	}
	budget, help, jsonOut, list, problem := parseCheckArgs(rest)
	if problem != "" {
		failWriter(stderr, "gobigo: check: "+problem)
		return exitFailure
	}
	if help {
		return printText(stdout, checkUsage())
	}

	r := runner{stdout: stdout, stderr: stderr, targets: list, packageMode: packageMode, jsonMode: jsonOut}
	origin, err := targets.NewDisplayBase(base)
	if err != nil {
		r.fail("gobigo: check: cannot resolve the current directory: " + report.Escape(err.Error()))
		return exitFailure
	}
	r.origin = origin

	// A selection error is reported and the run fails, but it does not stop the
	// targets that were resolved: naming one missing file with three good ones
	// still evaluates the three, so the diagnostic is not the only answer the run
	// has. Selection returns an error only for an unusable base or an empty
	// argument list, both of which are already covered above, so this is the
	// operational failure path rather than the ordinary one.
	selected, err := targets.Select(base, r.targets)
	if err != nil {
		r.fail("gobigo: check: " + report.Escape(err.Error()))
		return exitFailure
	}
	r.diagnostics(selected.Diagnostics)
	if !r.jsonMode {
		note := checkNote
		if r.packageMode {
			note = checkPackageNote
		}
		r.note(r.stdout, note)
	}
	// Every selected file is processed, and so is every diagnostic selection
	// produced: a target that could not be honoured does not stop the files that
	// were resolved, so naming a missing file with three good ones still evaluates
	// the three. Their failures are reported as they happen and outrank every
	// outcome at the end.
	var result checked
	if r.packageMode {
		result = r.evaluatePackage(budget, selected.Files)
	} else {
		result = r.evaluate(budget, selected.Files)
	}
	// The findings the files that did load produced are reported even when another
	// file failed: a finding that does not name the declaration it is about is not
	// actionable, and a failed target does not make the proven findings of the
	// siblings untrue. They are stated before the run's ending either way, because
	// the tally they belong to is only complete once every file is processed.
	summary := complexityqa.Aggregate(budget, result.run, result.gaps, result.typeGaps)
	if r.jsonMode {
		// Failed runs have diagnostics but no machine-readable verdict.
		if r.failed {
			return exitFailure
		}
		return r.emitJSON(summary, result.files)
	}
	if r.failed {
		// A run with an operational failure states no outcome at all. Printing
		// "outcome: pass" or "outcome: inconclusive" beneath a file that could not
		// be evaluated would be a verdict about a run whose evidence is incomplete,
		// so the report ends by saying the run failed and why the outcome is not
		// stated. The failure itself was reported when it happened.
		r.findings(summary)
		r.write(r.stdout, report.WrapUnder("", "run failed: a target or a file could not be evaluated, so "+
			"no outcome is stated")+"\n")
		return exitFailure
	}
	r.outcome(summary)
	// A stream failure outranks every outcome: a report or a diagnostic that did
	// not reach the user is not a successful report, whatever the analysis
	// decided.
	if r.failed {
		return exitFailure
	}
	return checkStatus(summary)
}

// checkStatus maps one summary's outcome to the command's exit status.
func checkStatus(summary complexityqa.Summary) int {
	switch summary.Outcome {
	case complexityqa.OutcomePass:
		return exitSuccess
	case complexityqa.OutcomeNeedsImprovement:
		return checkNeedsImprovement
	default:
		return checkInconclusive
	}
}

// emitJSON only runs after evaluation succeeds. A short write invalidates
// the document even if the writer returned a nil error.
func (r *runner) emitJSON(summary complexityqa.Summary, files []checkreport.File) int {
	if path, refused := invalidJSONPath(files); refused {
		r.fail("gobigo: check: cannot report a path that is not valid UTF-8: " + report.Escape(path))
		return exitFailure
	}
	doc := checkreport.New(summary, r.packageMode, files)
	data, err := json.Marshal(doc)
	if err != nil {
		r.fail("gobigo: check: cannot encode the report: " + report.Escape(err.Error()))
		return exitFailure
	}
	payload := append(data, '\n')
	if !r.writeReport("check", payload) {
		return exitFailure
	}
	return checkStatus(summary)
}

// JSON and comparison reports must reach stdout in full.
func (r *runner) writeReport(command string, payload []byte) bool {
	written, err := r.stdout.Write(payload)
	if err != nil || written != len(payload) {
		cause := "the write stopped short"
		if err != nil {
			cause = err.Error()
		}
		r.fail("gobigo: " + command + ": cannot write the report: " + report.Escape(cause))
		return false
	}
	return true
}

// All declaration paths come from this list. Reject invalid filenames
// before encoding/json can silently replace distinct bytes with U+FFFD.
func invalidJSONPath(files []checkreport.File) (string, bool) {
	for _, file := range files {
		if !utf8.ValidString(file.Path) {
			return file.Path, true
		}
	}
	return "", false
}

// parseCheckArgs validates a complete check invocation before any file is
// selected, loaded, or analyzed. The budget flag and the --json switch may
// precede or follow targets until --, and every argument after -- is a target.
// It refuses an empty, unsupported, or repeated budget, a repeated or valued
// --json, a malformed flag, and a missing target; unknown flags are never
// filenames.
func parseCheckArgs(args []string) (budget complexityqa.Budget, help, jsonOut bool, list []string, problem string) {
	afterSeparator := false
	budgetSeen := false

	for _, arg := range args {
		switch {
		case afterSeparator:
			if arg == "" {
				return complexityqa.Budget{}, false, false, nil, "empty target is not valid"
			}
			list = append(list, arg)
		case arg == "--":
			afterSeparator = true
		case arg == "-h" || arg == "--help":
			help = true
		case arg == jsonOption:
			if jsonOut {
				return complexityqa.Budget{}, false, false, nil, "repeated " + jsonOption + " flag; name it at most once"
			}
			jsonOut = true
		case arg == "":
			return complexityqa.Budget{}, false, false, nil, "empty target is not valid"
		case strings.HasPrefix(arg, jsonOption+"="):
			return complexityqa.Budget{}, false, false, nil, jsonOption + " takes no value; drop the =value"
		case arg == budgetOption, strings.HasPrefix(arg, budgetFlagPrefix):
			if budgetSeen {
				return complexityqa.Budget{}, false, false, nil, "repeated " + budgetOption + " option; name one budget"
			}
			// The budget is a long option with no bare form, so a lone "--max-time"
			// is malformed rather than a valueless flag.
			value, ok := strings.CutPrefix(arg, budgetFlagPrefix)
			if !ok {
				return complexityqa.Budget{}, false, false, nil,
					"missing value for " + budgetOption + "; use " + budgetFlagPrefix + budgetToken
			}
			if value != budgetToken {
				return complexityqa.Budget{}, false, false, nil, fmt.Sprintf(
					"unsupported time budget %q; use "+budgetFlagPrefix+budgetToken+
						" to select the constant time budget of %s per invocation",
					value, budgetLimit)
			}
			budgetSeen = true
			budget = complexityqa.Budget{Kind: complexityqa.BudgetConstantTime}
		case len(arg) > 1 && arg[0] == '-':
			return complexityqa.Budget{}, false, false, nil, fmt.Sprintf(
				"unknown flag %q; use -- before a name that begins with %q", arg, "-")
		default:
			list = append(list, arg)
		}
	}
	if !help && len(list) == 0 {
		return complexityqa.Budget{}, help, jsonOut, nil, "no targets specified; name a Go file, a directory, or a recursive pattern"
	}
	return budget, help, jsonOut, list, ""
}

// checked holds what processing every selected file produced. The two kinds of
// gap are kept apart because they mean different things for the run: a file that
// could not be loaded, parsed, or analyzed left its declarations unevaluated, while
// a file that was analyzed but whose own code the checker reported a problem in
// had its declarations evaluated and keeps their findings.
type checked struct {
	run complexityqa.Run
	// gaps counts the files whose declarations were not evaluated at all, which is
	// an operational failure of the run.
	gaps int
	// typeGaps counts the files that were analyzed completely but whose own code
	// the type checker reported a problem in. They keep the run inconclusive
	// without failing it, because the file was read and its proven findings stand.
	typeGaps int
	// files holds one metadata entry per loaded source, in the order the files
	// were loaded, gathered only for a JSON run. It feeds the report's file list;
	// the text report states the same facts as prose and needs none of it.
	files []checkreport.File
}

// Analyze all selected files before comparing any bounds. A later file
// can shadow a predeclared name an earlier one uses.
// Independent findings survive load errors, malformed directives and
// conflicts elsewhere.
func (r *runner) evaluate(budget complexityqa.Budget, files []string) checked {
	var result checked
	var collected []fileEvidence
	for _, path := range files {
		found, err := r.declarations(path)
		if err != nil {
			result.gaps++
			r.fail(r.display(path) + ": " + err.Error())
			continue
		}
		if r.jsonMode {
			// Every loaded source is listed, in load order, with the raw display
			// path. A file-mode target is always a selected file.
			result.files = append(result.files, checkreport.File{
				Path:     r.rawPath(path),
				Selected: true,
				TypeGap:  typeGap(found.report),
				Imports:  len(importsOf(found.file)),
			})
		}
		display := r.display(path)
		if problem := r.directives(display, found.exemptions); problem {
			// An attempted exclusion that is not a valid directive fails the run and
			// leaves the file unevaluated. Honoring the valid directives of a file
			// whose exclusions are partly malformed would grant coverage the
			// developer has not established, so nothing in the file is compared.
			result.gaps++
			continue
		}
		if typeGap(found.report) {
			result.typeGaps++
			r.fileTypeGap(display, found.file, found.report)
		}
		r.fileLimitations(display, found.file, found.report)
		collected = append(collected, fileEvidence{
			display:      display,
			dir:          filepath.Dir(found.file.Path),
			pkg:          found.usage.Package,
			shadows:      found.usage.Shadows,
			declarations: found.declarations,
			universe:     found.universe,
		})
	}
	// Bare inventories preserve the single-file analysis results.
	if budget.Selected() {
		withholdShadowedBounds(collected)
	}
	for _, evidence := range collected {
		result.run = merge(result.run, complexityqa.Budgeted(budget, evidence.declarations))
	}
	return result
}

// Type gaps in context files also prevent a pass. The checker resolves
// sibling declarations, so the single-file shadow guard is unnecessary.
func (r *runner) evaluatePackage(budget complexityqa.Budget, files []string) checked {
	var result checked
	r.runPackage(files, func(found packageEvidence) {
		// The raw display path is what the report names a declaration by and what
		// the JSON file list carries; the escaped display names the diagnostics.
		raw := r.rawPath(found.file.Path)
		if r.jsonMode {
			// Every loaded source is listed, in load order, including the context
			// files that supplied type evidence but are not targets.
			result.files = append(result.files, checkreport.File{
				Path:     raw,
				Selected: found.selected,
				TypeGap:  typeGap(found.report),
				Imports:  len(importsOf(found.file)),
			})
		}
		if typeGap(found.report) {
			result.typeGaps++
			r.fileTypeGap(found.display, found.file, found.report)
		}
		r.fileLimitations(found.display, found.file, found.report)
		if !found.selected {
			return
		}
		exemptions := exemption.Recognize(found.snapshot, found.file)
		if r.directives(found.display, exemptions) {
			// An attempted exclusion that is not a valid directive fails the run and
			// leaves the file unevaluated, exactly as it does in isolated mode.
			result.gaps++
			return
		}
		declarations, _ := named(found.report, nil, exemptions, found.file, raw)
		result.run = merge(result.run, complexityqa.Budgeted(budget, declarations))
	})
	return result
}

// Keep only the evidence needed after visiting a file. The two slices
// declarations and universe have matching indices.
type fileEvidence struct {
	display      string
	dir          string
	pkg          string
	shadows      []analysis.ShadowedType
	declarations []complexityqa.Declaration
	universe     []analysis.DeclarationUsage
}

type shadowConflict struct {
	// Name is the predeclared name the declaration hides.
	Name string
	// File is the display path of the shadowing file.
	File string
	// Line is the physical line the shadowing declaration begins on.
	Line int
}

// Only files in the same directory and package can share a shadow.
type shadowGroup struct {
	dir string
	pkg string
}

// Only files that passed discovery, analysis and directive checks participate.
// The type checker already resolves shadows within the declaring file.
func withholdShadowedBounds(collected []fileEvidence) {
	shadows := map[shadowGroup]map[string][]shadowConflict{}
	for _, evidence := range collected {
		for _, shadow := range evidence.shadows {
			group := shadowGroup{dir: evidence.dir, pkg: evidence.pkg}
			if shadows[group] == nil {
				shadows[group] = map[string][]shadowConflict{}
			}
			shadows[group][shadow.Name] = append(shadows[group][shadow.Name], shadowConflict{
				Name: shadow.Name,
				File: evidence.display,
				Line: shadow.Line,
			})
		}
	}
	for i := range collected {
		evidence := &collected[i]
		group := shadowGroup{dir: evidence.dir, pkg: evidence.pkg}
		for j := range evidence.declarations {
			declaration := &evidence.declarations[j]
			if declaration.Skip.Whole {
				continue
			}
			var conflicts []shadowConflict
			for _, name := range evidence.universe[j].Universe {
				conflicts = append(conflicts, shadows[group][name]...)
			}
			if len(conflicts) == 0 {
				continue
			}
			// Predeclared names and paths are sorted. Specs follow source order.
			withholdBound(declaration, shadowReason(conflicts))
		}
	}
}

// Clear the declaration and any remaining direct statements. A partial
// exemption cannot make a disputed type safe to use as evidence.
func withholdBound(declaration *complexityqa.Declaration, reason string) {
	declaration.Bound = analysis.Bound{}
	declaration.Reason = reason
	for k := range declaration.Statements {
		statement := &declaration.Statements[k]
		if statement.Excluded {
			continue
		}
		statement.Bound = analysis.Bound{}
		statement.Reason = reason
	}
}

func shadowReason(conflicts []shadowConflict) string {
	clauses := make([]string, 0, len(conflicts))
	for _, conflict := range conflicts {
		clauses = append(clauses, fmt.Sprintf(
			"%s is shadowed by %s line %d", shadowSubject(conflict.Name), conflict.File, conflict.Line))
	}
	return strings.Join(clauses, ". ") +
		". Single-file analysis cannot verify this bound"
}

// A hidden type, Boolean constant, constant, zero value or function invalidates a
// bound for a different reason, so each clause names the kind the declaration
// hides.
func shadowSubject(name string) string {
	switch analysis.Predeclared(name) {
	case analysis.PredeclaredBoolean:
		return "predeclared Boolean constant " + name
	case analysis.PredeclaredConstant:
		return "predeclared constant " + name
	case analysis.PredeclaredNil:
		return "predeclared zero value " + name
	case analysis.PredeclaredFunction:
		return "predeclared function " + name
	default:
		// A conflict always names a universe object, and a type is what remains.
		return "predeclared type " + name
	}
}

// directives reports every attempted exclusion that is not a valid directive, each
// with the physical path and line it was attempted at, and reports whether any
// were found.
//
// Every one of them fails the run: a developer who wrote an exclusion needs to know
// it did not take effect, and a check that dropped the attempt silently would
// report coverage the developer was told they had.
func (r *runner) directives(display string, recognized exemption.Result) bool {
	found := false
	for _, problem := range recognized.Problems {
		found = true
		text := display + ": " + lineText(problem.Line) + ": " + problem.Message
		r.fail("gobigo: check: " + report.Escape(text))
	}
	return found
}

// merge appends one file's evaluated run to another's, keeping the declarations in
// the order the files were selected.
func merge(base, addition complexityqa.Run) complexityqa.Run {
	base.Findings = append(base.Findings, addition.Findings...)
	base.Skipped = append(base.Skipped, addition.Skipped...)
	base.Partial = append(base.Partial, addition.Partial...)
	return base
}

// fileTypeGap attributes the diagnostic to the limited check on stderr. Even
// valid Go can trigger one when imports or sibling declarations are unavailable,
// and the gap prevents a pass. The text report states the file's limitations on
// stdout instead, and what it states differs by mode: the import caveat appears
// only in package mode, and only when the file declared imports. A JSON run
// states no limitations block, so stderr carries the count, the first diagnostic
// the analysis reported with its physical position whenever it has one, and the
// caveat when the file declared imports. Neither the checker's prose nor a line
// of the file's source is recovered here.
func (r *runner) fileTypeGap(display string, file syntax.File, result analysis.Report) {
	text := fmt.Sprintf("%s: GoBigO's limited check reported %d %s, so the run cannot pass",
		display, len(result.TypeErrors),
		noun(len(result.TypeErrors), "type error", "type errors"))
	if r.jsonMode {
		// A file the checker marked ill typed can carry no diagnostic of its own,
		// so the first one is stated only when the report holds one.
		if len(result.TypeErrors) > 0 {
			text += ": " + result.TypeErrors[0]
		}
		if len(importsOf(file)) > 0 {
			text += "; " + importCaveat
		}
	}
	r.write(r.stderr, "gobigo: check: "+report.Escape(text)+"\n")
}

// typeGap reports whether the analysis found a type problem in one file's own
// code. The flag and the diagnostics are both read, because they are the same
// finding stated two ways and either one is enough: a file the checker reported a
// problem in is not certified, whatever its report's fields happen to say about
// it.
func typeGap(result analysis.Report) bool {
	return result.IllTyped || len(result.TypeErrors) > 0
}

// display renders one selected path the way the report names it: relative to the
// current directory when it lies beneath it, and absolute otherwise, so a report
// never carries a path the reader cannot resolve and never quotes a machine path
// that belongs in a diagnostic rather than in a finding.
func (r *runner) display(path string) string {
	return report.Path(r.origin.Dir(), r.origin.For(path))
}

// rawPath is display before terminal escaping, for the JSON report, which needs
// the original text so that a literal escape sequence and a control character
// remain distinct.
func (r *runner) rawPath(path string) string {
	return report.RawPath(r.origin.Dir(), r.origin.For(path))
}

// importDependents qualifies the limitation when an import model applied.
func importDependents(modeled bool) string {
	if modeled {
		return "modeled operations contribute to conditional bounds and all other import-dependent work is unknown"
	}
	return "every operation that depends on one is unknown"
}

// Unloaded imports can explain a type gap without proving its cause.
const importCaveat = "imports were not loaded, so type checking is limited even for valid Go"

// fileLimitations states what the isolated evidence could not establish for one
// evaluated file: the imports it declared and never loaded, and the type problems
// the checker reported in its own code. Both bound what the file can prove, and
// the second can be large enough to bury the findings, so the count and the first
// diagnostic are stated and explain is named for the rest, exactly as analyze
// states them.
//
// The file the block belongs to is named on the group's own line, because a run
// over several files states this block once per file and a block that does not
// name its file cannot be told apart from another file's.
func (r *runner) fileLimitations(display string, file syntax.File, result analysis.Report) {
	// File metadata already carries these counts in JSON.
	if r.jsonMode {
		return
	}
	imports := importsOf(file)
	if len(imports) == 0 && !typeGap(result) {
		return
	}
	r.write(r.stdout, report.WrapUnder("",
		fmt.Sprintf("%s: analyzed with limitations:", report.Escape(display)))+"\n")
	if len(imports) > 0 {
		r.write(r.stdout, report.WrapUnder("    ", fmt.Sprintf(
			"imports were not loaded: %d %s; %s",
			len(imports), noun(len(imports), "import", "imports"), importDependents(result.ModeledOperation)))+"\n")
	}
	if typeGap(result) {
		if len(result.TypeErrors) > 0 {
			text := fmt.Sprintf("%d %s reported: %s", len(result.TypeErrors),
				noun(len(result.TypeErrors), "type error", "type errors"), report.Escape(result.TypeErrors[0]))
			if len(result.TypeErrors) > 1 {
				text += "; use gobigo explain for the full list"
			}
			r.write(r.stdout, report.WrapUnder("    ", text)+"\n")
		}
		if r.packageMode {
			if len(imports) > 0 {
				r.write(r.stdout, report.WrapUnder("    ", importCaveat)+"\n")
			}
			return
		}
		// The checker establishes the types of one file alone, with no importer and
		// no sibling declaration of the file's package loaded, so it lacks the
		// context to establish every type here. What it reports is a limit of that
		// evidence, and single-file checking alone cannot decide whether the
		// package is valid either way.
		r.write(r.stdout, report.WrapUnder("    ",
			"the checker establishes types in isolation and lacks the context of the rest of the package, so it "+
				"cannot establish every type here; single-file checking alone cannot determine whether the "+
				"package is valid")+"\n")
	}
}

// A single file still has its syntax tree while diagnostics and exclusions are resolved.
type evaluated struct {
	file         syntax.File
	declarations []complexityqa.Declaration
	universe     []analysis.DeclarationUsage
	usage        analysis.FileUsage
	exemptions   exemption.Result
	report       analysis.Report
}

// Load and check the selected file once.
func (r *runner) declarations(path string) (evaluated, error) {
	snapshots, err := source.Load([]string{path})
	if err != nil {
		return evaluated{}, fmt.Errorf("could not load the file: %s", report.Escape(err.Error()))
	}
	if len(snapshots) != 1 {
		return evaluated{}, fmt.Errorf("could not load the file: no source snapshot was loaded")
	}

	file := syntax.Discover([]source.Snapshot{snapshots[0]})[0]
	if !file.Complete {
		// A partial parse is a gap, not an inconclusive declaration: the parser
		// recovered a tree whose shapes and positions are not proof of anything,
		// so no declaration in this file was evaluated at all.
		return evaluated{}, fmt.Errorf("does not parse completely, so no declaration in it was evaluated: %s",
			report.Escape(parseDetail(file.Diagnostics)))
	}

	result, usage, err := analysis.AnalyzeWithUsage(file)
	if err != nil {
		return evaluated{}, fmt.Errorf("could not be analyzed: %s", report.Escape(err.Error()))
	}
	exemptions := exemption.Recognize(snapshots[0], file)
	// Each renderer escapes the path for its output format.
	declarations, universe := named(result, usage.Declarations, exemptions, file, r.rawPath(path))
	return evaluated{
		file:         file,
		declarations: declarations,
		universe:     universe,
		usage:        usage,
		exemptions:   exemptions,
		report:       result,
	}, nil
}

// Pair statements and directives by node identity. Filter the parallel
// usage records in the same pass so declarations on one line remain distinct.
//
// filePath is the declaration's unescaped display path. The text report escapes
// the whole line it prints and the JSON report encodes control characters itself,
// so neither needs a pre-escaped path and both read the raw one.
func named(result analysis.Report, usages []analysis.DeclarationUsage, exemptions exemption.Result,
	file syntax.File, filePath string) ([]complexityqa.Declaration, []analysis.DeclarationUsage) {
	assessed := statementsOf(result)
	var declarations []complexityqa.Declaration
	var universe []analysis.DeclarationUsage
	for i, res := range result.Results {
		if res.Kind != analysis.TargetFunction {
			continue
		}
		decl, _ := res.Target.Node.(*ast.FuncDecl)
		declaration := complexityqa.Declaration{
			File:   filePath,
			Line:   res.Target.Range.Start.Line,
			Name:   declarationName(res),
			Bound:  res.Time,
			Reason: res.Reason,
		}
		if decl != nil {
			declaration.Skip, declaration.Statements = skipOf(decl, exemptions, file, assessed)
		}
		// A declaration target this renderer does not know carries no exclusion,
		// because a directive cannot bind to it, and is evaluated whole.
		declarations = append(declarations, declaration)
		// Only isolated analysis tracks usage for the shadow guard.
		if usages != nil {
			universe = append(universe, usages[i])
		}
	}
	return declarations, universe
}

// skipOf states the exclusions the file's directives place on one declaration: a
// whole-declaration exclusion, or the direct statements of its body a directive
// names, each with the analysis result established for it.
//
// A declaration is narrowed only when a directive names at least one of its direct
// statements. Every direct statement of the body is then supplied, in source order,
// so the evaluator sees what the body holds and a list it had already trimmed could
// only ever understate what was assessed.
//
// The association is made here, once, by syntax identity: a statement a directive
// names is the very node the analysis reported a result for, so the statement is
// marked excluded as it is collected and the report's list of excluded statements
// and the evaluator's narrowing can never drift apart. No line is compared, so two
// direct statements that open on one line are told apart exactly.
func skipOf(decl *ast.FuncDecl, exemptions exemption.Result, file syntax.File,
	assessed map[ast.Stmt]complexityqa.Statement) (complexityqa.Skip, []complexityqa.Statement) {
	if found, ok := exemptions.Whole[decl]; ok {
		return complexityqa.Skip{Whole: true, Reason: found.Reason, Line: found.Line}, nil
	}
	if decl.Body == nil {
		return complexityqa.Skip{}, nil
	}
	var skip complexityqa.Skip
	statements := make([]complexityqa.Statement, 0, len(decl.Body.List))
	for _, stmt := range decl.Body.List {
		// A direct statement the analysis reported no result for is reported Missing
		// rather than left out: a bare block or an empty statement is structural and
		// the analyzer records nothing for it, and a scoped check must not read the
		// absence of a result as a statement that is fine.
		statement, ok := assessed[stmt]
		if !ok {
			statement = complexityqa.Statement{Missing: true, Line: nodeLine(file, stmt)}
		}
		if excluded, marked := exemptions.Statements[stmt]; marked {
			statement.Excluded = true
			skip.Excluded = append(skip.Excluded, complexityqa.Excluded{
				Line:   statement.Line,
				Reason: excluded.Reason,
			})
		}
		statements = append(statements, statement)
	}
	if len(skip.Excluded) == 0 {
		return complexityqa.Skip{}, nil
	}
	return skip, statements
}

// nodeLine returns the physical line one syntax node begins on, or zero when the
// syntax tree established none.
func nodeLine(file syntax.File, node ast.Node) int {
	if position := file.Physical(node.Pos()); position.Valid() {
		return position.Line
	}
	return 0
}

// statementsOf indexes one file's statement results by the syntax node they were
// reported for, so a declaration's own statements are found by identity.
func statementsOf(result analysis.Report) map[ast.Stmt]complexityqa.Statement {
	out := make(map[ast.Stmt]complexityqa.Statement)
	for _, res := range result.Results {
		if res.Kind != analysis.TargetStatement {
			continue
		}
		stmt, ok := res.Target.Node.(ast.Stmt)
		if !ok {
			continue
		}
		out[stmt] = complexityqa.Statement{
			Line:   res.Target.Range.Start.Line,
			Bound:  res.Time,
			Reason: res.Reason,
		}
	}
	return out
}

// declarationName renders a declaration's name with its receiver type, so two
// methods that share a name are told apart. The receiver's own name is not part
// of the signature: its type is what distinguishes the two.
func declarationName(res analysis.Result) string {
	decl, ok := res.Target.Node.(*ast.FuncDecl)
	if !ok {
		// The analyzer reports a declaration's name for every declaration target,
		// so this is the name rather than a signature; a declaration is never
		// dropped for a shape this renderer does not know.
		return res.Name
	}
	return signature(decl)
}

// findings prints one evaluated declaration per line, with the reason its bound
// is not a fit when there is one. Every evaluated declaration gets its own line,
// because a finding that does not name the declaration it is about is not
// actionable; the model note and the file-level limitations are not repeated per
// declaration.
func (r *runner) findings(summary complexityqa.Summary) {
	for _, finding := range summary.Findings {
		declaration := finding.Declaration
		text := fmt.Sprintf("%s: %s, %s: %s", declaration.File, declaration.Name,
			lineText(declaration.Line), report.Bound(declaration.Bound))
		r.write(r.stdout, report.WrapUnder("  ", report.Escape(text))+"\n")
		// A bound that grows names the size it grows in and the scope it is measured
		// over, because a bound that renders as Θ(1 + n) leaves the reader to find
		// out which parameter n is and what one unit of it counts. The line is
		// stated for every verdict a growing bound reaches, including a run with no
		// budget selected: the size is a fact about the bound, not about the policy.
		r.size(declaration.Bound, invocationScope)
		// A proven exceedance also names the budget it exceeds, because the bound on
		// its own line says what the declaration costs and not whether that is too
		// much. It is stated for an Over verdict alone: the other two verdicts
		// already say what happened on their own line.
		if finding.Verdict == complexityqa.VerdictOver {
			r.write(r.stdout, report.WrapUnder("      ", report.Escape(overBudget()))+"\n")
		}
		// The reason is stated only when it says something the bound itself does
		// not: a declaration within the budget needs no explanation, and a
		// conditional bound has already been tagged "(conditional)" on its own
		// line. The specific cause is stated once per affected declaration.
		if finding.Reason == "" {
			continue
		}
		r.write(r.stdout, report.WrapUnder("      ", report.Escape(finding.Reason))+"\n")
	}
	r.partials(summary.Partial)
	r.skipped(summary.Skipped)
}

// invocationScope is the scope a declaration's own bound is measured over.
const invocationScope = "one invocation of the declaration"

// executionScope is the scope one direct statement's bound is measured over.
const executionScope = "one execution of the statement"

// size states the input size one bound grows in, on its own indented line under the
// line that reports the bound, and prints nothing for a bound that carries no size.
//
// A bound of Θ(1 + n) names a letter, and a letter on its own is not a size: the line
// says which parameter's length it is and what one unit of the bound is measured
// against, so no reported time claim leaves a reader to recover either fact from
// somewhere else. The size is the analysis's own typed dimension, read from the bound
// and never from its rendered expression.
func (r *runner) size(bound analysis.Bound, scope string) {
	if size := sizeOf(bound, scope); size != "" {
		r.write(r.stdout, report.WrapUnder("      ", report.Escape(size))+"\n")
	}
}

// overBudget states which budget one proven exceedance exceeds.
//
// The size the bound grows in is stated beside the bound itself rather than repeated
// here, so the two lines together name the declaration, its bound, the size, the
// budget, and the outcome without either sentence carrying the other's work.
func overBudget() string {
	return "exceeds the " + budgetLimit + " per invocation budget selected with " +
		budgetOption + "=" + budgetToken
}

// partials prints the declarations a directive narrowed to their remaining direct
// statements. Each is stated as partial coverage and never as a certificate: the
// declaration's own inclusive bound is kept as context, the excluded statements are
// named with the reason their own directive states, and every remaining statement
// is reported with the bound the analysis established for it and the outcome that
// bound reached.
func (r *runner) partials(partials []complexityqa.Partial) {
	for _, partial := range partials {
		declaration := partial.Declaration
		// Both counts are printed as numbers beside the noun rather than folded
		// into it: noun picks the spelling from a count, so a count other than one
		// would otherwise lose its number and read "statements assessed".
		text := fmt.Sprintf("%s: %s, %s: partial coverage, %d %s excluded by directive, %d %s assessed, "+
			"declaration bound %s", declaration.File, declaration.Name, lineText(declaration.Line),
			len(partial.Excluded), noun(len(partial.Excluded), "statement", "statements"),
			len(partial.Assessed), noun(len(partial.Assessed), "statement", "statements"),
			report.Bound(declaration.Bound))
		r.write(r.stdout, report.WrapUnder("  ", report.Escape(text))+"\n")
		// The declaration's own bound is a time claim like any other, so a bound that
		// grows names its size here too rather than only in the whole-declaration
		// report.
		r.size(declaration.Bound, invocationScope)
		for _, excluded := range partial.Excluded {
			r.write(r.stdout, report.WrapUnder("      ", report.Escape(fmt.Sprintf(
				"excluded %s by directive: %s", lineText(excluded.Line), excluded.Reason)))+"\n")
		}
		for _, assessed := range partial.Assessed {
			r.write(r.stdout, report.WrapUnder("      ", report.Escape(assessedText(assessed)))+"\n")
		}
	}
}

// assessedText renders one assessed direct statement: its physical line, the bound
// the analysis established for it, the size that bound grows in when it grows in
// one, and the specific cause when that bound is not a fit. A statement the analysis
// reported no result for is stated as missing rather than as unknown or as fine,
// because nothing was established for it and the coverage of its declaration is
// incomplete.
func assessedText(assessed complexityqa.Assessed) string {
	if assessed.Missing {
		return fmt.Sprintf("%s: no result reported, so the coverage is incomplete",
			lineText(assessed.Line))
	}
	text := fmt.Sprintf("%s: %s", lineText(assessed.Line), report.Bound(assessed.Bound))
	// A statement's bound is per execution, so its size is stated against that scope
	// and not against the invocation the declaration is measured over.
	if size := sizeOf(assessed.Bound, executionScope); size != "" {
		text += ", " + size
	}
	// A statement proven to exceed the budget says so on its own line, with the line
	// it sits on and the size that bound grows in: a statement over the budget is a
	// finding in its own right, and a tally elsewhere in the report cannot stand in
	// for naming the statement.
	if assessed.Verdict == complexityqa.VerdictOver {
		text += ", " + overBudget()
	}
	if assessed.Reason != "" {
		text += ", " + assessed.Reason
	}
	return text
}

// skipped prints the declarations a directive excluded from evaluation entirely.
// Each is stated with its verified identity, its location, and the reason the
// developer gave, and it is never stated as passed or failed.
func (r *runner) skipped(skipped []complexityqa.Skipped) {
	for _, entry := range skipped {
		declaration := entry.Declaration
		text := fmt.Sprintf("%s: %s, %s: excluded by directive, %s: %s", declaration.File, declaration.Name,
			lineText(declaration.Line), lineText(entry.Line), entry.Reason)
		r.write(r.stdout, report.WrapUnder("  ", report.Escape(text))+"\n")
	}
}

// outcome prints the run's findings, the budget it applied, the counts, and its
// outcome. The two kinds of file gap are reported apart, because only one of them
// left its declarations unevaluated.
func (r *runner) outcome(summary complexityqa.Summary) {
	r.findings(summary)
	if !summary.Budget.Selected() {
		r.write(r.stdout, report.WrapUnder("", "budget: none selected")+"\n")
		r.write(r.stdout, report.WrapUnder("", report.Escape(noBudgetNote))+"\n")
	} else {
		r.write(r.stdout, report.WrapUnder("", fmt.Sprintf(
			"budget: %s %s per invocation, selected with %s=%s", summary.Budget.Kind, budgetLimit,
			budgetOption, budgetToken))+"\n")
	}
	// The counts are stated as a tally rather than as one wrapped sentence: they
	// are the numbers a reader checks a run against, and breaking one across
	// lines makes it harder to read than the report needs to be. The split of the
	// inconclusive declarations is stated on the same line, because "unknown" and
	// "no budget selected" are different things and a run with a budget must not
	// leave the reader to guess which one they are looking at.
	r.write(r.stdout, fmt.Sprintf("evaluated %d %s: %d within, %d over, %d inconclusive (%d established, "+
		"%d conditional, %d unknown)\n",
		summary.Counts.Evaluated, noun(summary.Counts.Evaluated, "declaration", "declarations"),
		summary.Counts.Within, summary.Counts.Over, summary.Counts.Inconclusive,
		summary.Counts.Established, summary.Counts.Conditional, summary.Counts.Unknown))
	// The two kinds of gap are counted apart, because they say different things:
	// a file that could not be evaluated left its declarations unevaluated, and a
	// file with a type-checking gap had them evaluated but not certified.
	r.write(r.stdout, fmt.Sprintf("%d %s could not be evaluated, %d with a type-checking gap\n",
		summary.Gaps, noun(summary.Gaps, "file", "files"), summary.TypeGaps))
	// The exempted work is counted apart from the evaluated declarations, because
	// an exclusion removes a unit from evaluation rather than deciding it. Both
	// counts stay zero on a file with no directives, so the tally of a run without
	// any is exactly what it was before the directive existed.
	if len(summary.Skipped) > 0 || summary.Statements.Excluded > 0 {
		r.write(r.stdout, fmt.Sprintf("%d %s excluded by directive, %d %s partially checked: %d %s excluded, "+
			"%d %s assessed\n",
			len(summary.Skipped), noun(len(summary.Skipped), "declaration", "declarations"),
			len(summary.Partial), noun(len(summary.Partial), "declaration", "declarations"),
			summary.Statements.Excluded, noun(summary.Statements.Excluded, "statement", "statements"),
			summary.Statements.Total, noun(summary.Statements.Total, "statement", "statements")))
	}
	// The assessed statements are tallied on a line of their own, and apart from the
	// declaration tally above: they are statements, not declarations, and a partially
	// checked declaration is counted in no declaration verdict at all. Stating the
	// split here is what keeps "0 over" among the declarations from reading as though
	// nothing in the run exceeded the budget when one assessed statement did.
	if summary.Statements.Total > 0 || summary.Statements.Excluded > 0 {
		r.write(r.stdout, fmt.Sprintf("assessed %d %s: %d within, %d over, %d inconclusive, %d missing\n",
			summary.Statements.Total, noun(summary.Statements.Total, "statement", "statements"),
			summary.Statements.Within, summary.Statements.Over, summary.Statements.Inconclusive,
			summary.Statements.Missing))
	}
	r.write(r.stdout, report.WrapUnder("", "outcome: "+outcomeText(summary))+"\n")
}

// outcomeText names the run's outcome, qualified when part of what it assessed was
// statement-scoped coverage.
//
// A pass is the outcome that has to be qualified: a run that passes over a
// partially checked declaration passes for the statements it assessed and not for
// the declaration as a whole, and an unqualified "pass" would read as a
// whole-declaration certificate the run never produced. The other two outcomes
// certify nothing, so there is nothing to distinguish.
func outcomeText(summary complexityqa.Summary) string {
	if summary.Outcome == complexityqa.OutcomePass && len(summary.Partial) > 0 {
		return summary.Outcome.String() + " (partial coverage)"
	}
	return summary.Outcome.String()
}

// checkUsage is the help check prints for itself.
func checkUsage() string {
	return `gobigo check [--package] [--max-time=constant] [--json] [--] TARGET...

Report the time complexity of the named functions and methods of the selected
targets, and — when a budget is selected — whether each is within it.

check is read-only. By default, it analyzes selected files independently.
It never builds or executes your source or loads dependencies.

Budget:
  --max-time=` + budgetToken + `  Evaluate the named functions and methods against a constant time budget
                      of ` + budgetLimit + ` per invocation. This is the only budget this release
                      supports, and ` + budgetToken + ` is its only accepted value. The flag may precede
                      or follow the targets.

The value is the ASCII token ` + budgetToken + `, not a mathematical expression. Θ(1) is the
measured tight bound the analysis reports for a constant-time declaration, and
` + budgetLimit + ` is the upper limit that budget is stated in; neither expression is ever a flag
value.

Without --max-time no budget is selected: the command still reports every named
declaration with the bound the analysis established for it and an accurate count,
but no policy was chosen, so nothing is evaluated against one and the run is
inconclusive. No declaration is ever certified without a selected budget.

Exemptions:
  A function, a method, or one direct statement of a body can be labeled as
  expensive but necessary work and excluded from budget evaluation, with the
  developer's own reason. Each declaration below carries one directive of its
  own:

      //gobigo:skip-check external system requires the full audit
      func Audit(rows []Row) { ... }

      func Save(rows []Row) int {
          //gobigo:skip-check stable ordering is required by the export format
          sortRows(rows)
          return 1
      }

  The directive is exact and case sensitive, begins immediately after "//" with
  no space, and is followed by a space and a nonblank reason. In the doc group
  of a function or method it excludes the whole declaration; on a line of its own
  immediately above one direct statement of a body it excludes that one
  statement, a marked loop included with its body. A marked loop is one
  statement whatever its header holds, so an initializer or a post statement in
  the header does not change what the directive binds to.

  A declaration is excluded one way or the other. A doc-group directive and a
  statement directive of the same declaration state two different exclusions, so
  the pair overlaps and fails the run.

  An exclusion is not a bound. It removes the unit from evaluation and changes
  nothing the analysis reports about its cost. A wholly excluded declaration is
  listed with its identity, its location, and its reason, and is counted apart,
  never marked passed or failed. A partially excluded declaration keeps the bound
  the analysis established for it as context, its remaining direct statements are
  evaluated individually by their own results, and the report says the coverage
  is partial: no whole-declaration certificate is produced, an unknown or
  unsupported result among them stays unresolved, and the cost of the exempt code
  is never inferred by subtraction. A statement proven over the budget is labeled
  on its own line with the physical line it sits on, the size its bound grows in,
  and the budget it exceeds, and the assessed statements are tallied on a line of
  their own apart from the declaration counts, so a statement violation is never
  hidden behind a declaration tally that counts none. A selection with nothing
  left to evaluate is inconclusive.

  Only those two placements are recognized. A directive above a nested statement,
  inside a closure body, above a bare block, or against a file, a range, or any
  other target excludes nothing, and nothing is inherited from an enclosing
  scope. A directive-shaped comment that is malformed — no reason, a space after
  "//", sharing its line with code, detached from its target, ambiguous above two
  statements on one line or against a statement that shares a line with another
  direct statement, overlapping the other exclusion of its declaration, nested,
  or stated twice for the same target — fails the run with the physical path and
  line it was attempted at, and the file it is in is left unevaluated. Lookalikes
  inside strings, raw strings, rune literals, ordinary prose, and block comments
  are not directives and are not reported, and the directive is spelled as the
  file itself spells it: a token the parser only reads one way is not this
  directive.

Every evaluated declaration is reported with its file, its physical line, its
name with its receiver type where it has one, and the bound the analysis
established for it, with the analysis's own specific reason when that bound is
not a fit: the assumption a conditional bound rests on, or the unsupported
construct behind an unknown one. A declaration within the budget carries no
reason, because the bound on its line already says what happened. A bound that
grows states the size it grows in and the scope it is measured over on the line
beneath it, whether or not a budget was selected. The run then states the budget
it applied, the per-verdict counts with the split of the inconclusive declarations
into established, conditional, and unknown, the number of files that could not be
fully evaluated, the tally of the individually assessed statements when any
declaration was partially checked, and its outcome.

Outcomes:
  pass              a budget was selected, every evaluated named declaration is
                    within it, and no file left anything unresolved. A pass over
                    a partially checked declaration is reported as
                    "pass (partial coverage)": it certifies the statements that
                    were assessed and not the declaration they sit in.
  needs improvement at least one declaration is proven to exceed the budget
  inconclusive      nothing was evaluated, some bound could not be compared with
                    the budget, or some file could not be fully evaluated

A file the type checker reported a problem in is not fully evaluated: the
declaration the problem sits in has no established cost, and although the
file's independent declarations keep their findings and their within-budget
verdict, the run cannot pass over that file. The gap is reported at the file it
concerns, and it keeps the run inconclusive rather than failing it, because the
file loaded and was analyzed. A missing sibling declaration can limit
single-file analysis. In package mode a type error in any active file prevents a
pass, even when the file only supplies context. Neither mode loads imports.

Only the constant time budget is supported. An established bound that grows
with an input size exceeds this budget. Examples include a full slice traversal,
a loop over an integer parameter with N = max(0, n), and a halving loop or
recursion with N = max(1, n). The finding names the declaration, the bound,
its input size and the selected budget. A conditional bound, an unknown cost
or missing evidence leaves the finding inconclusive.

Targets: Go files, directories, and recursive patterns such as ./..., in any mix
and with overlapping targets, resolved against the current directory. Standalone
files work without a module or a Git repository. A symbolic link is never
followed. By default, selecting only a symbolic link produces a notice and
the outcome is inconclusive.

Flags:
  --json       Write one gobigo.check/v1 JSON object to stdout on exit 0, 2 or 3.
               Diagnostics stay on stderr. Discard output on exit 1.
  --package    Check active non-test files together in each directory.
               Generated files can supply context. The budget applies only
               to selected active files. If none are active, check exits 1.
  -h, --help   Show this help and exit.
  --           Treat every remaining argument as a target, so a file whose name
               begins with "-" can be named. Targets named before -- are kept.

Exit status:
  0  pass
  1  invalid invocation or target, an attempted exclusion that is not a valid
     directive, or a load, parse, analysis, or output failure. A run with an
     operational failure states no outcome.
  2  needs improvement: a declaration is proven to exceed the budget
  3  inconclusive: nothing evaluated — including a selection every part of which
     is excluded by directive — an unevaluated declaration, or a file that could
     not be fully evaluated

Examples:
  gobigo check allocator.go
  gobigo check --max-time=` + budgetToken + ` allocator.go
  gobigo check --max-time=` + budgetToken + ` ./...
  gobigo check --json --max-time=constant ./... > check.json
  gobigo check -- allocator.go -weird-name.go
`
}
