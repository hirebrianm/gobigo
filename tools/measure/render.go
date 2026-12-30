package main

import (
	"strconv"
	"strings"
)

// baselineGo and baselinePlatform are the toolchain and platform the measurement
// baseline of docs/concept.md was recorded with.
const (
	baselineGo       = "go1.27.4"
	baselinePlatform = "Darwin/arm64"
)

// columnHeadings are the measurement table's columns, in the order the figures
// are stored. Every one is counted from the evidence: the declaration figures
// from the check report, the statement and storage figures from the explain
// output of the same run. Each storage measure gets its own column, because one
// figure for all of them would let a gained additional row cancel a lost output
// row.
var columnHeadings = buildHeadings()

// buildHeadings names one column per storage measure, in the order spaceMeasures
// counts them, so a measure and its column cannot drift apart.
func buildHeadings() []string {
	headings := []string{
		"Evaluated", "Established", "Conditional", "Unknown",
		"Bounded statements", "Statement headers",
		"Declarations with space",
	}
	for _, measure := range spaceMeasures {
		headings = append(headings, strings.ToUpper(measure[:1])+measure[1:]+" rows")
	}
	return append(headings, "Within", "Over", "Inconclusive")
}

// render states the whole report from one reconciliation. Every figure it prints
// was counted and every compatibility check was made before it got here, so this
// only lays the counted figures out and states nothing of its own.
func render(doc comparison) string {
	var out strings.Builder
	out.WriteString("# GoBigO measurement reconciliation\n\n")
	writeProvenance(&out, doc)
	writeCorpus(&out)
	writeMeasurements(&out, doc)
	writeCommands(&out, doc)
	writeGross(&out, doc)
	writeTransitions(&out, doc)
	return out.String()
}

// writeProvenance states what was measured and with what, and qualifies a run
// whose toolchain or platform is not the one the baseline was recorded on. The
// toolchain's own paths stay out: they are this machine's private directories and
// no figure depends on them. The input fingerprints state the bytes each group's
// runs read: group1's cover the archived corpus the pin exports, while groups 2
// and 3 carry no historical digest, so their figures state the current sources
// and nothing older than this capture. The tool's own state names the commit,
// the condition Git reports over it and the object IDs of the bytes that
// reconciled the capture; the reconciler is built from the working tree.
func writeProvenance(out *strings.Builder, doc comparison) {
	environment := "matches the pinned baseline"
	if !doc.pinned {
		environment = "differs from the pinned baseline " + baselineGo + " on " + baselinePlatform +
			", so these figures are not the baseline's"
	}
	rows := [][]string{
		{"Base revision", "`" + doc.settings.base + "`"},
		{"Candidate revision", "`" + doc.settings.candidate + "`"},
		{"Corpus pin", "`" + doc.settings.corpus + "`; it fixes group1's targets only"},
		{"Groups 2 and 3", "the local directories " + baselineReference + " lists; no digest pins their history"},
		{"Input fingerprints", inputFingerprints(doc)},
		{"Repository HEAD", "`" + doc.tool.head + "`"},
		{"Tool sources", doc.tool.state + " over " + toolScope},
		{"Measurement driver", "`" + doc.tool.scriptBlob + "`"},
		{"Reconciliation tool", "`" + doc.tool.toolBlob + "` built from the working tree"},
		{"Toolchain", "`" + doc.settings.goVersion + "` on `" + doc.settings.platform + "`"},
		{"Baseline environment", environment},
		{"Repeats", "every command ran twice per group and revision, and the capture stops when " +
			"the second run differs in stdout, stderr or exit status"},
	}
	out.WriteString("## Provenance\n\n")
	out.WriteString(table([]string{"Item", "Value"}, rows))
	out.WriteString("Group1's fingerprint covers the archive of the pin's cmd/ and internal/ trees, which\n" +
		"the export isolates and only these runs read. Groups 2 and 3 carry no historical digest: the\n" +
		"baseline lists those directories but recorded no content hash, so their fingerprints state the\n" +
		"sources as these runs read them, equivalence with the baseline is assumed, and the checks\n" +
		"around each run cannot exclude a transient change.\n\n")
	if doc.dirty {
		out.WriteString("Git reported changes over " + toolScope + " while this tool ran. Retain local\n" +
			"sources to reproduce this run; the blob IDs identify the script and the binary, but\n" +
			"the changes may not affect either. Which paths differed are not stated.\n\n")
	}
}

// inputFingerprints states each group's input digest, grouped by what it covers:
// the archived corpus for group1 and the current external sources for the other
// two, whose fingerprints have nothing historical to be compared against.
func inputFingerprints(doc comparison) string {
	return "group1 `" + doc.fingerprints[0] + "` over the archived corpus; groups 2 and 3 `" +
		doc.fingerprints[1] + "` and `" + doc.fingerprints[2] + "` over the current sources"
}

// writeCorpus names the three groups and what each one measures.
func writeCorpus(out *strings.Builder) {
	rows := make([][]string, 0, len(corpusGroups))
	for _, group := range corpusGroups {
		rows = append(rows, []string{group, groupLabels[group]})
	}
	out.WriteString("## Corpus\n\n")
	out.WriteString(table([]string{"Group", "Targets"}, rows))
	out.WriteString("Groups 2 and 3 name absolute directories on one machine, and both revisions read\n" +
		"the same ones.\n\n")
}

// writeMeasurements states both sides' figures for every group and for the three
// groups together, with the movement between them.
func writeMeasurements(out *strings.Builder, doc comparison) {
	header := append([]string{"Group", "Side"}, columnHeadings...)
	rows := make([][]string, 0, len(doc.rows))
	for _, row := range doc.rows {
		rows = append(rows, sideRow(row.group, row.side, row.figures))
	}
	out.WriteString("## Measurements\n\n")
	out.WriteString(table(header, rows))
	out.WriteString("Statement counts use headers with exactly four leading spaces, including those inside " +
		"loops or branches at that depth. Bounded includes conditional results. A local bound proves no " +
		"whole declaration.\n\n")
}

// sideRow states one side's figures, or the net movement between two.
func sideRow(group, side string, figures measurements) []string {
	row := []string{group, side}
	for _, figure := range figures {
		row = append(row, strconv.Itoa(figure))
	}
	return row
}

// writeCommands states each group's command statuses and whether the two revisions
// produced the same output. No total exit is stated: the groups are separate
// invocations, and a sum of their statuses would be a figure no run produced.
func writeCommands(out *strings.Builder, doc comparison) {
	rows := make([][]string, 0, len(doc.commands))
	for _, row := range doc.commands {
		rows = append(rows, []string{
			row.group, row.command, strconv.Itoa(row.baseExit), strconv.Itoa(row.candidateExit),
			equal(row.stdoutEqual), equal(row.stderrEqual),
		})
	}
	out.WriteString("## Commands\n\n")
	out.WriteString(table([]string{"Group", "Command", "Base exit", "Candidate exit", "Stdout equal", "Stderr equal"}, rows))
}

// equal states one stream equality the way the table states it.
func equal(same bool) string {
	if same {
		return "yes"
	}
	return "no"
}

// writeGross states how many records of each population newly supported a bound
// and how many lost one, per group and for all three together, zeros included.
func writeGross(out *strings.Builder, doc comparison) {
	header := []string{"Population", "Movement"}
	header = append(header, corpusGroups...)
	header = append(header, "All groups")
	rows := make([][]string, 0, len(doc.gross))
	for _, row := range doc.gross {
		rows = append(rows, row.cells())
	}
	out.WriteString("## Newly supported and lost\n\n")
	out.WriteString(table(header, rows))
	out.WriteString("A declaration, a statement or a storage row is newly supported when its rendered\n" +
		"bound reached an established or conditional class and lost when it left one. A case heading is\n" +
		"neither of those two classes, because it states no single bound.\n\n")
}

// writeTransitions states every movement between the two revisions, grouped by the
// population it moved in and the direction it moved, for each group and for all
// three together.
func writeTransitions(out *strings.Builder, doc comparison) {
	header := []string{"Domain", "Movement"}
	header = append(header, corpusGroups...)
	header = append(header, "All groups")
	rows := make([][]string, 0, len(doc.movements))
	for _, row := range doc.movements {
		rows = append(rows, row.cells())
	}
	out.WriteString("## Movements\n\n")
	out.WriteString(table(header, rows))
	out.WriteString("A count is a movement of one record both revisions measured, and a comparison is\n" +
		"refused unless the two revisions measured the same records. A population with no row did not move\n" +
		"in that group, and a zero is a count of zero. Gains and losses are never netted. A statement and a\n" +
		"storage measure are compared by the bound the run rendered; only a declaration also compares its\n" +
		"whole reported time, which moves on its own when the assumptions, dimensions or evidence behind an\n" +
		"unchanged bound are restated.\n\n")
}

// cells states one counted line's cells: the population and the movement it
// names, one figure per group and their total.
func (row countRow) cells() []string {
	cells := []string{row.domain, row.movement}
	for _, figure := range row.perGroup {
		cells = append(cells, strconv.Itoa(figure))
	}
	return append(cells, strconv.Itoa(row.total))
}

// table renders rows as a Markdown table, with the first column left aligned and
// the rest right aligned.
func table(header []string, rows [][]string) string {
	var out strings.Builder
	out.WriteString("| " + strings.Join(header, " | ") + " |\n")
	separator := make([]string, len(header))
	for index := range separator {
		separator[index] = "---"
		if index > 0 {
			separator[index] = "---:"
		}
	}
	out.WriteString("| " + strings.Join(separator, " | ") + " |\n")
	for _, row := range rows {
		out.WriteString("| " + strings.Join(row, " | ") + " |\n")
	}
	out.WriteString("\n")
	return out.String()
}
