package main

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/hirebrianm/gobigo/internal/checkreport"
	"github.com/hirebrianm/gobigo/internal/paths"
	"github.com/hirebrianm/gobigo/internal/report"
	"github.com/hirebrianm/gobigo/internal/source"
)

// protectFlag is the one optional flag compare accepts. It asks the comparison
// to hold the baseline report's proofs in place while every declaration is
// still checked for new violations.
const protectFlag = "--protect-proven"

// runCompare implements compare. It reads two saved gobigo.check/v1 reports,
// hands them to checkreport.Compare, or to checkreport.CompareProtected under
// --protect-proven, and renders what that decided. It opens nothing but the two
// named files and never builds, executes or resolves anything the reports name.
// The whole report is rendered before anything reaches the stream, so a run that
// fails states no result.
func runCompare(args []string, stdout, stderr io.Writer) int {
	list, help, protect, problem := parseCompareArgs(args)
	if problem != "" {
		failWriter(stderr, "gobigo: compare: "+problem)
		return exitFailure
	}
	if help {
		return printText(stdout, compareUsage())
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
	// Protection is a decision about the baseline's proofs, so it is taken from
	// the same two documents under the same policy either way.
	var comparison checkreport.Comparison
	if protect {
		comparison, err = checkreport.CompareProtected(reports[0], reports[1])
	} else {
		comparison, err = checkreport.Compare(reports[0], reports[1])
	}
	if err != nil {
		r.fail("gobigo: compare: " + compareCause(strings.TrimPrefix(err.Error(), "checkreport: ")))
		return exitFailure
	}

	payload := compareReport(reports, list[0], list[1], comparison, protect)
	if !r.writeReport("compare", []byte(payload)) {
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
// opened. Only -h, --help, --protect-proven and -- are recognised, so no other
// flag is read as a file, and exactly two names are taken in order: the older
// report first. The one flag is taken before -- and never twice. A lone "-" is a
// name, because it names a file. Unknown flags are never filenames.
func parseCompareArgs(args []string) (list []string, help, protect bool, problem string) {
	afterSeparator := false
	for _, arg := range args {
		switch {
		case afterSeparator:
			if arg == "" {
				return nil, false, false, "empty report name is not valid"
			}
			list = append(list, arg)
		case arg == "--":
			afterSeparator = true
		case arg == "-h" || arg == "--help":
			help = true
		case arg == protectFlag:
			if protect {
				return nil, false, false, "flag " + protectFlag + " is given more than once"
			}
			protect = true
		case arg == "":
			return nil, false, false, "empty report name is not valid"
		case len(arg) > 1 && arg[0] == '-':
			return nil, false, false, fmt.Sprintf(
				"unknown flag %q; compare takes exactly two report files and the optional %s, "+
					"use -- before a name that begins with %q", arg, protectFlag, "-")
		default:
			list = append(list, arg)
		}
	}
	if help {
		return nil, true, false, ""
	}
	if len(list) != 2 {
		return nil, false, false, fmt.Sprintf(
			"compare needs exactly two report files, the older first and the newer second; got %d", len(list))
	}
	return list, false, protect, ""
}

// compareReport assembles the output after validating both reports. protect
// marks the opt-in scope, which adds the proof counts, says what they cover and
// names the files the two reports mark with a type gap; every change and count
// the plain comparison states is printed either way.
func compareReport(reports [2]checkreport.Report, before, after string, comparison checkreport.Comparison, protect bool) string {
	var out strings.Builder
	out.WriteString("Constant budget comparison\n")
	out.WriteString("  mode: " + report.Escape(reports[0].Mode) + "\n")
	out.WriteString("  before: " + report.Escape(before) + "\n")
	out.WriteString("  after: " + report.Escape(after) + "\n")

	out.WriteString("\nChanges:\n")
	if len(comparison.Changes) == 0 {
		out.WriteString("  none\n")
	} else {
		// One change is exactly one physical line, however long the names it
		// carries: wrapping would split a file name or a receiver across lines.
		for _, change := range comparison.Changes {
			line := changeLine(change)
			if protect && change.LostBaselineProof() {
				// The marker rides the change it belongs to, so a long log can
				// be searched for the losses without a second listing.
				line += lostProofMarker
			}
			out.WriteString("  " + line + "\n")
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
	if protect {
		out.WriteString("\n" + block("  ", "Protected proofs "+protectFlag, protection(comparison)))
		// A count of gaps leaves a reviewer to find the files, so the protected run
		// names them. It states no verdict of its own, and it stands beside every
		// other result, a proved new violation included.
		if gaps := typeGapFiles(reports); len(gaps) > 0 {
			out.WriteString("\nFiles with a type gap:\n")
			for _, gap := range gaps {
				out.WriteString("  " + gap + "\n")
			}
		}
	}

	var cautions []string
	if protect {
		cautions = append(cautions, protectionCautions(comparison)...)
		if comparison.BeforeStatementsOver > 0 || comparison.AfterStatementsOver > 0 {
			cautions = append(cautions, fmt.Sprintf(
				"Assessed statements over budget: %d before, %d after. Statements cannot be matched across reports to identify new or resolved violations. Review these statements separately.",
				comparison.BeforeStatementsOver, comparison.AfterStatementsOver))
		}
	}
	if comparison.Ambiguous > 0 {
		cautions = append(cautions, "Repeated names in the same file prevent a unique match.")
	}
	if comparison.Removed > 0 {
		cautions = append(cautions, "Removed declarations count as incomplete, never as resolved.")
	}
	// Every removal already contributes one incomplete declaration.
	if comparison.Incomplete > comparison.Removed {
		cautions = append(cautions, "Some declarations lack a conclusive verdict in one or both reports.")
	}
	if comparison.BeforeTypeGaps > 0 || comparison.AfterTypeGaps > 0 {
		cautions = append(cautions, "Type-checking gaps limit the comparison.")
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

// typeGapFiles names every file the two reports mark with a type gap, unselected
// context files included, one line per occurrence stating its side, its selection
// and its escaped path. The before side comes first, each side sorted by its raw
// path, so the listing never depends on the order the check loaded its files in.
func typeGapFiles(reports [2]checkreport.Report) []string {
	lines := make([]string, 0)
	for index, side := range [2]string{"before", "after"} {
		var gapped []checkreport.File
		for _, file := range reports[index].Files {
			if file.TypeGap {
				gapped = append(gapped, file)
			}
		}
		slices.SortStableFunc(gapped, func(a, b checkreport.File) int { return cmp.Compare(a.Path, b.Path) })
		for _, file := range gapped {
			selection := "context"
			if file.Selected {
				selection = "selected"
			}
			lines = append(lines, side+": "+report.Escape(file.Path)+" ("+selection+")")
		}
	}
	return lines
}

// protection states what the opt-in policy requires and the two counts it
// decides on. The counts state retention of a conclusive verdict, so they say
// nothing about cost or compliance beyond the proofs they name.
func protection(comparison checkreport.Comparison) []string {
	retained, lost := comparison.ProtectedProofs, comparison.LostProofs
	return []string{
		"Requires a conclusive verdict for every baseline proof, and still checks for new violations everywhere.",
		"Other incomplete declarations stay visible and do not establish compliance.",
		fmt.Sprintf("%d of %d baseline proofs retained, %d lost",
			retained, retained+lost, lost),
		"These counts state retention of a conclusive verdict, not unchanged cost or continued compliance.",
	}
}

// protectionCautions states why the protected run reached no conclusion. The
// shared cautions already cover ambiguity and type gaps, so only the two proof
// counts need their own words here.
func protectionCautions(comparison checkreport.Comparison) []string {
	if comparison.LostProofs > 0 {
		return []string{fmt.Sprintf("%d lost %s. A proof is lost when its key is removed, renamed, ambiguous, skipped, partial or inconclusive.",
			comparison.LostProofs, noun(comparison.LostProofs, "baseline proof", "baseline proofs"))}
	}
	if comparison.ProtectedProofs == 0 {
		return []string{"The older report proved no unique whole declaration, so there is nothing to protect."}
	}
	return nil
}

// lostProofMarker is the fixed suffix a protected report appends to the one
// change line of every declaration that costs a baseline proof. It is stable
// text on the line the change already occupies, so a large log can be searched
// for the losses; the counts and the caution still state them in full.
const lostProofMarker = " [lost baseline proof]"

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
	return `gobigo compare [--protect-proven] BEFORE.json AFTER.json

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

--protect-proven requires a conclusive verdict for every baseline proof
and still checks for new violations everywhere. Other incomplete
declarations stay visible and do not establish compliance: exit 0 means
the baseline's proofs were retained, not that the package is within
budget. Assessed statements over budget in either report also hold the
run at exit 3, unless a new whole-declaration violation wins with exit
2, because statements cannot be matched across the two reports.

Flags:
  -h, --help          Show this help and exit.
  --protect-proven    Protect the baseline's proofs; see docs/check.md.
  --                  Treat the remaining arguments as filenames.

Exit status:
  0  no new violations, even if existing violations remain; under
     --protect-proven, every baseline proof must also be retained and
     no assessed statement over budget in either report
  1  operational failure: invalid invocation, unreadable or incompatible
     reports, or a write error
  2  new violations, which outrank every inconclusive result
  3  inconclusive: a type gap, ambiguity, incomplete coverage, no matches,
     or under --protect-proven a baseline proof lost or absent or an
     assessed statement over budget in either report
`
}
