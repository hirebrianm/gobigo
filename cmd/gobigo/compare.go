package main

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/hirebrianm/gobigo/internal/checkreport"
	"github.com/hirebrianm/gobigo/internal/paths"
	"github.com/hirebrianm/gobigo/internal/report"
	"github.com/hirebrianm/gobigo/internal/source"
)

// runCompare implements compare. It reads two saved gobigo.check/v1 reports,
// hands them to checkreport.Compare, and renders what that decided. It opens
// nothing but the two named files and never builds, executes or resolves
// anything the reports name. The whole report is rendered before anything
// reaches the stream, so a run that fails states no result.
func runCompare(args []string, stdout, stderr io.Writer) int {
	list, help, problem := parseCompareArgs(args)
	if problem != "" {
		failWriter(stderr, "gobigo: compare: "+problem)
		return exitFailure
	}
	if help {
		return printCompareUsage(stdout)
	}

	r := runner{stdout: stdout, stderr: stderr}

	// Both names are resolved before either file is opened, so a name that
	// traverses a symbolic link is reported the same way on whichever side of the
	// pair it stands. paths.Resolve establishes the base itself.
	physical := make([]string, len(list))
	for index, name := range list {
		path, err := paths.Resolve(base, name)
		if err != nil {
			r.fail("gobigo: compare: " + report.Escape(name) + ": " + report.Escape(err.Error()))
			return exitFailure
		}
		physical[index] = path
	}
	// source.Load enforces the same regular-file rule selection does, on paths
	// that have already been resolved to physical ones.
	snapshots, err := source.Load(physical)
	if err != nil {
		r.fail("gobigo: compare: " + report.Escape(err.Error()))
		return exitFailure
	}
	if len(snapshots) != len(list) {
		r.fail("gobigo: compare: could not read both report files")
		return exitFailure
	}

	// Both documents are decoded, and their compatibility is settled, before any
	// result is written: a comparison over one readable report and one unreadable
	// one states nothing.
	var reports [2]checkreport.Report
	for index, snapshot := range snapshots {
		decoded, err := checkreport.Decode(snapshot.Data)
		if err != nil {
			r.fail("gobigo: compare: " + report.Escape(list[index]) + ": " + compareCause(err.Error()))
			return exitFailure
		}
		reports[index] = decoded
	}
	comparison, err := checkreport.Compare(reports[0], reports[1])
	if err != nil {
		r.fail("gobigo: compare: " + compareCause(strings.TrimPrefix(err.Error(), "checkreport: ")))
		return exitFailure
	}

	payload := compareReport(reports[0].Mode, list[0], list[1], comparison)
	written, err := stdout.Write([]byte(payload))
	if err != nil || written != len(payload) {
		cause := "the write stopped short"
		if err != nil {
			cause = err.Error()
		}
		r.fail("gobigo: compare: cannot write the report: " + report.Escape(cause))
		return exitFailure
	}
	return compareStatus(comparison.Outcome)
}

// compareStatus maps one comparison outcome to the command's exit status. An
// outcome the comparison does not state fails closed to inconclusive, so no
// unstated verdict can read as a clean one.
func compareStatus(outcome string) int {
	switch outcome {
	case "new_violations":
		return checkNeedsImprovement
	case "no_new_violations":
		return exitSuccess
	default:
		return checkInconclusive
	}
}

// parseCompareArgs validates a complete compare invocation before any report is
// opened. Only -h, --help and -- are recognised, so no other flag is read as a
// file, and exactly two names are taken in order: the older report first. A lone
// "-" is a name, because it names a file. Unknown flags are never filenames.
func parseCompareArgs(args []string) (list []string, help bool, problem string) {
	afterSeparator := false
	for _, arg := range args {
		switch {
		case afterSeparator:
			if arg == "" {
				return nil, false, "empty report name is not valid"
			}
			list = append(list, arg)
		case arg == "--":
			afterSeparator = true
		case arg == "-h" || arg == "--help":
			help = true
		case arg == "":
			return nil, false, "empty report name is not valid"
		case len(arg) > 1 && arg[0] == '-':
			return nil, false, fmt.Sprintf(
				"unknown flag %q; compare takes exactly two report files and accepts no other flag, "+
					"use -- before a name that begins with %q", arg, "-")
		default:
			list = append(list, arg)
		}
	}
	if help {
		return nil, true, ""
	}
	if len(list) != 2 {
		return nil, false, fmt.Sprintf(
			"compare needs exactly two report files, the older first and the newer second; got %d", len(list))
	}
	return list, false, ""
}

// compareReport assembles the output after validating both reports.
func compareReport(mode, before, after string, comparison checkreport.Comparison) string {
	var out strings.Builder
	out.WriteString("Constant budget comparison\n")
	out.WriteString("  mode: " + report.Escape(mode) + "\n")
	out.WriteString("  before: " + report.Escape(before) + "\n")
	out.WriteString("  after: " + report.Escape(after) + "\n")

	out.WriteString("\nChanges:\n")
	if len(comparison.Changes) == 0 {
		out.WriteString("  none\n")
	} else {
		// One change is exactly one physical line, however long the names it
		// carries: wrapping would split a file name or a receiver across lines.
		for _, change := range comparison.Changes {
			out.WriteString("  " + changeLine(change) + "\n")
		}
	}

	counts := []string{
		fmt.Sprintf("%d matched, %d of them unchanged", comparison.Matched, comparison.Unchanged),
		fmt.Sprintf("%d added", comparison.Added),
		fmt.Sprintf("%d removed", comparison.Removed),
		fmt.Sprintf("%d ambiguous", comparison.Ambiguous),
		fmt.Sprintf("%d incomplete", comparison.Incomplete),
		fmt.Sprintf("%d new over budget", comparison.NewOver),
		fmt.Sprintf("%d resolved", comparison.Resolved),
		fmt.Sprintf("%d type gaps before, %d after", comparison.BeforeTypeGaps, comparison.AfterTypeGaps),
	}
	out.WriteString("\nCounts:\n" + block("  ", "", counts))

	var cautions []string
	if comparison.Ambiguous > 0 {
		cautions = append(cautions, "Repeated names in the same file prevent a unique match.")
	}
	if comparison.Incomplete > 0 {
		cautions = append(cautions, "Some declarations were removed, excluded or lacked a whole verdict.")
	}
	if comparison.Matched == 0 {
		cautions = append(cautions, "No declarations matched uniquely across both reports.")
	}
	if len(cautions) > 0 {
		out.WriteString("\n" + block("  ", "Caution", cautions))
	}
	out.WriteString("\nScope: saved reports only. Existing violations can remain.\n")
	out.WriteString("\noutcome: " + strings.ReplaceAll(comparison.Outcome, "_", " ") + "\n")
	return out.String()
}

// changeLine keeps each escaped filename and declaration together on one line.
func changeLine(change checkreport.Change) string {
	identity := report.Escape(change.File) + ": " + report.Escape(change.Name)
	before, after := lineSpelling(change.Before), lineSpelling(change.After)
	if change.Kind == "ambiguous" && before == "-" && after == "-" {
		// Neither side carries one unique line for the key, so there is no old and
		// new line to state.
		return identity + ": ambiguous (no unique match)"
	}
	return fmt.Sprintf("%s, line %s → line %s: %s, %s → %s",
		identity, before, after,
		kindWords(change.Kind), stateSpelling(change.Before), stateSpelling(change.After))
}

func lineSpelling(state checkreport.State) string {
	switch state.Status {
	case "absent", "ambiguous":
		return "-"
	}
	return strconv.Itoa(state.Line)
}

func stateSpelling(state checkreport.State) string {
	if state.Growth == "" {
		return state.Status
	}
	return state.Status + "/" + state.Growth
}

func kindWords(kind string) string {
	switch kind {
	case "new_over":
		return "new violation"
	default:
		// added, removed, resolved, changed and ambiguous read the same as the kind
		// they are named by.
		return kind
	}
}

// causeBounds is the most bytes one diagnostic prints of a failure cause, so a
// document carrying a huge member name cannot make the refusal carry it whole.
const causeBounds = 160

// compareCause states one failure cause for a diagnostic: escaped, trimmed, and
// bounded. The cut lands on a rune boundary and the ellipsis marks the rest as
// withheld, so the cause is still identifiable without dumping the document.
func compareCause(cause string) string {
	cause = report.Escape(strings.TrimSpace(cause))
	if len(cause) <= causeBounds {
		return cause
	}
	cut := causeBounds
	for cut > 0 && !utf8.RuneStart(cause[cut]) {
		cut--
	}
	return fmt.Sprintf("%s… (%d characters withheld)", cause[:cut], len(cause)-cut)
}

// compareUsage renders compare's help.
func compareUsage() string {
	return `gobigo compare BEFORE.json AFTER.json

Find new violations of the constant-time budget in two gobigo.check/v1
reports. The command reads the two files only. It never reads Go source.

Run the first command before changing the code and the second afterward.
Use the same targets and the same mode on both revisions.
  gobigo check --json --max-time=constant TARGET... > before.json
  gobigo check --json --max-time=constant TARGET... > after.json
Reports from check exits 0, 2 and 3 are usable. Discard output on exit 1.

Matches use the file and name, receiver type included. Line numbers can
change. Duplicate names are ambiguous. Skipped or partial declarations
and missing evidence leave the comparison incomplete.

Flags:
  -h, --help   Show this help and exit.
  --           Treat the remaining arguments as filenames.

Exit status:
  0  no new violations, even if existing violations remain
  1  invalid invocation, unreadable or incompatible reports, or a write error
  2  new violations, even if some results are inconclusive
  3  inconclusive due to gaps, ambiguity, incomplete coverage or no matches
`
}

// printCompareUsage writes compare's help and reports whether it reached the
// stream. A help text that stopped short is a failure, as a report is.
func printCompareUsage(stdout io.Writer) int {
	usage := compareUsage()
	written, err := stdout.Write([]byte(usage))
	if err == nil && written != len(usage) {
		err = io.ErrShortWrite
	}
	if err != nil {
		return exitFailure
	}
	return exitSuccess
}
