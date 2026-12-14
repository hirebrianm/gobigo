package main

import (
	"fmt"
	"go/ast"
	"io"
	"strings"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/complexityqa"
	"github.com/hirebrianm/gobigo/internal/paths"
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
	budget, help, list, problem := parseCheckArgs(args)
	if problem != "" {
		failWriter(stderr, "gobigo: check: "+problem)
		return exitFailure
	}
	if help {
		return printCheckUsage(stdout)
	}

	r := runner{stdout: stdout, stderr: stderr, targets: list}
	origin, err := paths.Base(base)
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
	r.note(r.stdout, checkNote)
	// Every selected file is processed, and so is every diagnostic selection
	// produced: a target that could not be honoured does not stop the files that
	// were resolved, so naming a missing file with three good ones still evaluates
	// the three. Their failures are reported as they happen and outrank every
	// outcome at the end.
	checked := r.evaluate(budget, selected.Files)
	// The findings the files that did load produced are reported even when another
	// file failed: a finding that does not name the declaration it is about is not
	// actionable, and a failed target does not make the proven findings of the
	// siblings untrue. They are stated before the run's ending either way, because
	// the tally they belong to is only complete once every file is processed.
	summary := complexityqa.Aggregate(budget, checked.findings, checked.gaps, checked.typeGaps)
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

// parseCheckArgs validates a complete check invocation before any file is
// selected, loaded, or analyzed. The budget flag may precede or follow targets
// until --, and every argument after -- is a target. It refuses an empty,
// unsupported, or repeated budget, a malformed flag, and a missing target;
// unknown flags are never filenames.
func parseCheckArgs(args []string) (budget complexityqa.Budget, help bool, list []string, problem string) {
	afterSeparator := false
	budgetSeen := false

	for _, arg := range args {
		switch {
		case afterSeparator:
			if arg == "" {
				return complexityqa.Budget{}, false, nil, "empty target is not valid"
			}
			list = append(list, arg)
		case arg == "--":
			afterSeparator = true
		case arg == "-h" || arg == "--help":
			help = true
		case arg == "":
			return complexityqa.Budget{}, false, nil, "empty target is not valid"
		case arg == budgetOption, strings.HasPrefix(arg, budgetFlagPrefix):
			if budgetSeen {
				return complexityqa.Budget{}, false, nil, "repeated " + budgetOption + " option; name one budget"
			}
			// The budget is a long option with no bare form, so a lone "--max-time"
			// is malformed rather than a valueless flag.
			value, ok := strings.CutPrefix(arg, budgetFlagPrefix)
			if !ok {
				return complexityqa.Budget{}, false, nil,
					"missing value for " + budgetOption + "; use " + budgetFlagPrefix + budgetToken
			}
			if value != budgetToken {
				return complexityqa.Budget{}, false, nil, fmt.Sprintf(
					"unsupported time budget %q; use "+budgetFlagPrefix+budgetToken+
						" to select the constant time budget of %s per invocation",
					value, budgetLimit)
			}
			budgetSeen = true
			budget = complexityqa.Budget{Kind: complexityqa.BudgetConstantTime}
		case len(arg) > 1 && arg[0] == '-':
			return complexityqa.Budget{}, false, nil, fmt.Sprintf(
				"unknown flag %q; use -- before a name that begins with %q", arg, "-")
		default:
			list = append(list, arg)
		}
	}
	if !help && len(list) == 0 {
		return complexityqa.Budget{}, help, nil, "no targets specified; name a Go file, a directory, or a recursive pattern"
	}
	return budget, help, list, ""
}

// checked holds what processing every selected file produced. The two kinds of
// gap are kept apart because they mean different things for the run: a file that
// could not be loaded, parsed, or analyzed left its declarations unevaluated, while
// a file that was analyzed but whose own code the checker reported a problem in
// had its declarations evaluated and keeps their findings.
type checked struct {
	findings []complexityqa.Finding
	// gaps counts the files whose declarations were not evaluated at all, which is
	// an operational failure of the run.
	gaps int
	// typeGaps counts the files that were analyzed completely but whose own code
	// the type checker reported a problem in. They keep the run inconclusive
	// without failing it, because the file was read and its proven findings stand.
	typeGaps int
}

// evaluate loads, discovers, analyzes, and evaluates every selected file, and
// returns what they produced. Every file is processed: a file that cannot be
// loaded, does not parse completely, or cannot be analyzed is reported, and the
// remaining files are still evaluated, so one bad file never hides the findings of
// a good one.
func (r *runner) evaluate(budget complexityqa.Budget, files []string) checked {
	var result checked
	for _, path := range files {
		found, err := r.declarations(path)
		if err != nil {
			result.gaps++
			r.fail(r.display(path) + ": " + err.Error())
			continue
		}
		display := r.display(path)
		result.findings = append(result.findings, complexityqa.Budgeted(budget, found.declarations)...)
		if typeGap(found.report) {
			result.typeGaps++
			r.fileTypeGap(display, found.report)
		}
		r.fileLimitations(display, found.file, found.report)
	}
	return result
}

// fileTypeGap reports the type-checking gap of one analyzed file on the diagnostic
// stream, at the file it concerns: the count the checker's own report carries and
// why the file cannot license a pass. The diagnostics themselves are stated once,
// in the file's limitations block on the report stream, so this says only what the
// gap costs the run and does not repeat them.
//
// It is a gap rather than an operational failure. The file loaded, parsed, and was
// analyzed, and its independent declarations were evaluated and keep their
// findings; what the checker reported means part of the file has no established
// cost, so the run cannot pass over it. Operational failures are the load, parse,
// analyze, target, and stream errors, and those keep exit status 1.
func (r *runner) fileTypeGap(display string, result analysis.Report) {
	text := fmt.Sprintf("%s: %d %s in this file's own code, so no declaration in it is certified and the "+
		"run cannot pass", display, len(result.TypeErrors),
		noun(len(result.TypeErrors), "type error", "type errors"))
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
	return report.Path(r.origin, path)
}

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
	imports := importsOf(file)
	if len(imports) == 0 && !typeGap(result) {
		return
	}
	r.write(r.stdout, report.WrapUnder("",
		fmt.Sprintf("%s: analyzed with limitations:", report.Escape(display)))+"\n")
	if len(imports) > 0 {
		r.write(r.stdout, report.WrapUnder("    ", fmt.Sprintf(
			"imports were not loaded: %d %s; every operation that depends on one is unknown",
			len(imports), noun(len(imports), "import", "imports")))+"\n")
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
		// The checker establishes the types of one file alone, with no importer and
		// no sibling declaration of the file's package loaded, so it lacks the
		// context to establish every type here. What it reports is a limit of that
		// evidence and not a claim that the file is wrong.
		r.write(r.stdout, report.WrapUnder("    ",
			"the checker establishes types in isolation, so it lacks the context of the rest of the package "+
				"and cannot establish every type here; a problem it reports is not by itself evidence that this "+
				"valid Go file is ill typed")+"\n")
	}
}

// evaluated is one selected file's analysis: the syntax it was discovered from,
// the named declarations the check evaluates, and the report those declarations
// came from, which is what the file's limitations are stated from.
type evaluated struct {
	file         syntax.File
	declarations []complexityqa.Declaration
	report       analysis.Report
}

// declarations loads one selected file and returns the named declarations the
// analysis bounded for it. The file is read once, through the same read-only
// loading, discovery, and analysis the read-only commands use.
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

	result, err := analysis.Analyze(file)
	if err != nil {
		return evaluated{}, fmt.Errorf("could not be analyzed: %s", report.Escape(err.Error()))
	}
	return evaluated{
		file:         file,
		declarations: named(result, r.display(path)),
		report:       result,
	}, nil
}

// named reduces one file's analysis report to the named declarations a check
// evaluates: the functions and methods, each with its own physical position and
// the bound the analysis reported for it. Statements, expressions, and function
// literals are not named declarations and are not evaluated; they are what
// explain reports.
func named(result analysis.Report, display string) []complexityqa.Declaration {
	var declarations []complexityqa.Declaration
	for _, res := range result.Results {
		if res.Kind != analysis.TargetFunction {
			continue
		}
		declarations = append(declarations, complexityqa.Declaration{
			File:   display,
			Line:   res.Target.Range.Start.Line,
			Name:   declarationName(res),
			Bound:  res.Time,
			Reason: res.Reason,
		})
	}
	return declarations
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
		// The reason is stated only when it says something the bound itself does
		// not: a declaration within the budget needs no explanation, and a
		// conditional bound has already been tagged "(conditional)" on its own
		// line. The specific cause is stated once per affected declaration.
		if finding.Reason == "" {
			continue
		}
		r.write(r.stdout, report.WrapUnder("      ", report.Escape(finding.Reason))+"\n")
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
	r.write(r.stdout, report.WrapUnder("", "outcome: "+summary.Outcome.String())+"\n")
}

// checkUsage is the help check prints for itself.
func checkUsage() string {
	return `gobigo check [--max-time=constant] [--] TARGET...

Report the time complexity of the named functions and methods of the selected
targets, and — when a budget is selected — whether each is within it.

check is read-only. It selects the targets once, loads each selected file once,
discovers its syntax, analyzes it in isolation, and evaluates the declarations it
found. It writes nothing, builds nothing, executes nothing, resolves no
dependency, and reads no file outside the selected set.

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

Every evaluated declaration is reported with its file, its physical line, its
name with its receiver type where it has one, and the bound the analysis
established for it, with the analysis's own specific reason when that bound is
not a fit: the assumption a conditional bound rests on, or the unsupported
construct behind an unknown one. A declaration within the budget carries no
reason, because the bound on its line already says what happened. The run then
states the budget it applied, the per-verdict counts with the split of the
inconclusive declarations into established, conditional, and unknown, the number
of files that could not be fully evaluated, and its outcome.

Outcomes:
  pass              a budget was selected, every evaluated named declaration is
                    within it, and no file left anything unresolved
  needs improvement at least one declaration is proven to exceed the budget
  inconclusive      nothing was evaluated, some bound could not be compared with
                    the budget, or some file could not be fully evaluated

A file the type checker reported a problem in is not fully evaluated: the
declaration the problem sits in has no established cost, and although the
file's independent declarations keep their findings and their within-budget
verdict, the run cannot pass over that file. The gap is reported at the file it
concerns, and it keeps the run inconclusive rather than failing it, because the
file loaded and was analyzed. The checker establishes types in isolation, with no
importer and no sibling declaration of the file's package loaded, so it lacks the
context to establish every type in one file: what it reports is a limit of that
evidence and not a claim about the file, and a valid file is never read as ill
typed for a sibling it did not load. Unresolved imports stay a stated
single-file limitation for the same reason.

This release supports a constant time budget only, and the analyzer supports a
constant time bound only, so a declaration whose bound is unknown, conditional,
or not established is inconclusive rather than a violation. The analyzer cannot
yet report a bound larger than a constant, so no run over real source can
demonstrate a budget violation today; the comparison contract supports that
verdict and is exercised on synthetic growth facts in its own tests. A loop, an
opaque call, or missing evidence is never read as an exceedance.

Targets: Go files, directories, and recursive patterns such as ./..., in any mix
and with overlapping targets, resolved against the current directory. Standalone
files work without a module or a Git repository. A symbolic link is never
followed: naming one is a notice, not a failure, and a run that selects nothing
else evaluates nothing and is inconclusive.

Flags:
  -h, --help   Show this help and exit.
  --           Treat every remaining argument as a target, so a file whose name
               begins with "-" can be named. Targets named before -- are kept.

Exit status:
  0  pass
  1  invalid invocation or target, or a load, parse, analysis, or output
     failure. A run with an operational failure states no outcome.
  2  needs improvement: a declaration is proven to exceed the budget
  3  inconclusive: nothing evaluated, an unevaluated declaration, or a file
     that could not be fully evaluated

Examples:
  gobigo check allocator.go
  gobigo check --max-time=` + budgetToken + ` allocator.go
  gobigo check --max-time=` + budgetToken + ` ./...
  gobigo check -- allocator.go -weird-name.go
`
}

// printCheckUsage writes check's help and reports whether it succeeded.
func printCheckUsage(stdout io.Writer) int {
	if _, err := fmt.Fprint(stdout, checkUsage()); err != nil {
		return exitFailure
	}
	return exitSuccess
}
