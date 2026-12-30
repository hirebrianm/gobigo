package main

import (
	"errors"
	"fmt"
	"maps"
	"slices"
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

// measurements are the figures one side states for one corpus group, in the order
// columnHeadings names them.
type measurements []int

// document is one reconciled pair of revisions.
type document struct {
	settings  settings
	base      []evidence
	candidate []evidence
	// fingerprints are the input digests the driver states for each group, in
	// the order corpusGroups lists them. They name the bytes the runs read; the
	// report states them apart from the figures they were measured over.
	fingerprints []string
	// tool is the driver's own state: the commit and working tree its reconciler
	// was built from, and the object IDs of the bytes that ran.
	tool toolState
}

// render states the whole report. Every group's movements are counted first, so a
// group whose two revisions did not measure the same records refuses the report
// rather than leaving a table of figures nobody verified.
func render(doc document) (string, error) {
	if len(doc.fingerprints) != len(corpusGroups) {
		return "", errors.New("the capture states no input fingerprint for every group")
	}
	perGroup := make([]map[movementKey]int, len(corpusGroups))
	totals := make([]map[string]gross, len(corpusGroups))
	for index, group := range corpusGroups {
		moved, counted, err := movements(doc.base[index], doc.candidate[index])
		if err != nil {
			return "", fmt.Errorf("%s: %w", group, err)
		}
		perGroup[index], totals[index] = moved, counted
	}
	var out strings.Builder
	out.WriteString("# GoBigO measurement reconciliation\n\n")
	writeProvenance(&out, doc)
	writeCorpus(&out)
	writeMeasurements(&out, doc)
	writeCommands(&out, doc)
	writeGross(&out, totals)
	writeTransitions(&out, perGroup)
	return out.String(), nil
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
func writeProvenance(out *strings.Builder, doc document) {
	environment := "matches the pinned baseline"
	if doc.settings.goVersion != baselineGo || doc.settings.platform != baselinePlatform {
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
	if doc.tool.state == "dirty" {
		out.WriteString("Git reported changes over " + toolScope + " while this tool ran. Local sources\n" +
			"are retained to reproduce this run; the blob IDs identify the script and the binary, but\n" +
			"the changes may not affect either. Which paths differed are not stated.\n\n")
	}
}

// inputFingerprints states each group's input digest, grouped by what it covers:
// the archived corpus for group1 and the current external sources for the other
// two, whose fingerprints have nothing historical to be compared against.
func inputFingerprints(doc document) string {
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

// measure counts one side's evidence for one group, in the order columnHeadings
// names it.
func measure(side evidence) measurements {
	counts := side.report.Counts
	declarations, rows := storageCount(side.parsed.decls)
	bounded := 0
	for _, statement := range side.parsed.stmts {
		if proved(classOf(statement.Bound)) {
			bounded++
		}
	}
	figures := measurements{
		counts.Evaluated, counts.Established, counts.Conditional, counts.Unknown,
		bounded, len(side.parsed.stmts), declarations,
	}
	for _, name := range spaceMeasures {
		figures = append(figures, rows[name])
	}
	return append(figures, counts.Within, counts.Over, counts.Inconclusive)
}

// writeMeasurements states both sides' figures for every group and for the three
// groups together, with the movement between them.
func writeMeasurements(out *strings.Builder, doc document) {
	header := append([]string{"Group", "Side"}, columnHeadings...)
	var rows [][]string
	totals := [2]measurements{blank(), blank()}
	for index, group := range corpusGroups {
		was, now := measure(doc.base[index]), measure(doc.candidate[index])
		rows = append(rows, sideRow(group, "base", was), sideRow(group, "candidate", now),
			sideRow(group, "net", subtract(now, was)))
		accumulate(&totals[0], was)
		accumulate(&totals[1], now)
	}
	rows = append(rows,
		sideRow("all groups", "base", totals[0]),
		sideRow("all groups", "candidate", totals[1]),
		sideRow("all groups", "net", subtract(totals[1], totals[0])))
	out.WriteString("## Measurements\n\n")
	out.WriteString(table(header, rows))
	out.WriteString("Statement counts use headers with exactly four leading spaces, including those inside " +
		"loops or branches at that depth. Bounded includes conditional results. A local bound proves no " +
		"whole declaration.\n\n")
}

// blank returns zeroed figures for every column.
func blank() measurements { return make(measurements, len(columnHeadings)) }

// accumulate adds one group's figures into a running total.
func accumulate(total *measurements, figures measurements) {
	for index := range *total {
		(*total)[index] += figures[index]
	}
}

// subtract states the net movement between two sides' figures, signed so a
// regression cannot read as a gain.
func subtract(now, was measurements) measurements {
	out := make(measurements, len(was))
	for index := range out {
		out[index] = now[index] - was[index]
	}
	return out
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
func writeCommands(out *strings.Builder, doc document) {
	commands := []struct {
		name   string
		exit   func(evidence) int
		stdout func(evidence) string
		stderr func(evidence) string
	}{
		{"check --package --json --max-time=constant", func(side evidence) int { return side.checkExit },
			func(side evidence) string { return side.check.Stdout },
			func(side evidence) string { return side.check.Stderr }},
		{"explain --package", func(side evidence) int { return side.explainExit },
			func(side evidence) string { return side.explain.Stdout },
			func(side evidence) string { return side.explain.Stderr }},
	}
	rows := make([][]string, 0, 2*len(corpusGroups))
	for index, group := range corpusGroups {
		for _, command := range commands {
			was, now := doc.base[index], doc.candidate[index]
			rows = append(rows, []string{
				group, command.name,
				strconv.Itoa(command.exit(was)), strconv.Itoa(command.exit(now)),
				equal(command.stdout(was), command.stdout(now)),
				equal(command.stderr(was), command.stderr(now)),
			})
		}
	}
	out.WriteString("## Commands\n\n")
	out.WriteString(table([]string{"Group", "Command", "Base exit", "Candidate exit", "Stdout equal", "Stderr equal"}, rows))
}

// equal states whether two captured streams are the same.
func equal(was, now string) string {
	if was == now {
		return "yes"
	}
	return "no"
}

// grossDomains are the populations the report states newly supported and lost
// totals for, in the order it lists them.
var grossDomains = []string{"declaration bound", "statement bound", "storage row"}

// writeGross states how many records of each population gained a proved bound and
// how many lost one, per group and for all three together, zeros included. The
// figures are counted from the matched records themselves and are not the
// difference of any two totals, so a population that gained and lost the same
// number states both.
func writeGross(out *strings.Builder, groups []map[string]gross) {
	header := []string{"Population", "Movement"}
	header = append(header, corpusGroups...)
	header = append(header, "All groups")
	counters := []struct {
		name string
		pick func(gross) int
	}{
		{"newly supported", func(value gross) int { return value.gained }},
		{"lost", func(value gross) int { return value.lost }},
	}
	rows := make([][]string, 0, 2*len(grossDomains))
	for _, domain := range grossDomains {
		total := gross{}
		for _, counts := range groups {
			total.gained += counts[domain].gained
			total.lost += counts[domain].lost
		}
		for _, counter := range counters {
			row := []string{domain, counter.name}
			for _, counts := range groups {
				row = append(row, strconv.Itoa(counter.pick(counts[domain])))
			}
			row = append(row, strconv.Itoa(counter.pick(total)))
			rows = append(rows, row)
		}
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
func writeTransitions(out *strings.Builder, groups []map[movementKey]int) {
	seen := map[movementKey]bool{}
	for _, counts := range groups {
		for key := range counts {
			seen[key] = true
		}
	}
	sorted := slices.SortedFunc(maps.Keys(seen), func(left, right movementKey) int {
		if compare := strings.Compare(left.Domain, right.Domain); compare != 0 {
			return compare
		}
		return strings.Compare(left.Movement, right.Movement)
	})
	header := []string{"Domain", "Movement"}
	header = append(header, corpusGroups...)
	header = append(header, "All groups")
	rows := make([][]string, 0, len(sorted))
	for _, key := range sorted {
		total := 0
		for _, counts := range groups {
			total += counts[key]
		}
		row := []string{key.Domain, key.Movement}
		for _, counts := range groups {
			row = append(row, strconv.Itoa(counts[key]))
		}
		row = append(row, strconv.Itoa(total))
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		// A population the two revisions measured identically still gets its row,
		// because a missing row would read as a figure this report did not reach.
		rows = append(rows, []string{"none", "no movement", "0", "0", "0", "0"})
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

// movements counts one group's movements between the two revisions, keyed by the
// population a record belongs to and the direction it moved in, and the newly
// supported and lost totals of those same matched records. Nothing is netted: two
// directions that cancel are two counts. One matched pair of declarations supplies
// every domain it is read in, so the two sides are checked once and each
// population is walked once.
func movements(base, candidate evidence) (map[movementKey]int, map[string]gross, error) {
	if err := sameKeys(base.parsed.decls, candidate.parsed.decls); err != nil {
		return nil, nil, err
	}
	if err := sameKeys(base.parsed.stmts, candidate.parsed.stmts); err != nil {
		return nil, nil, err
	}
	counts := map[movementKey]int{}
	count := func(domain, movement string) {
		if movement != "" {
			counts[movementKey{Domain: domain, Movement: movement}]++
		}
	}
	var declarations, statements, storage gross
	for key, was := range base.parsed.decls {
		now := candidate.parsed.decls[key]
		count("declaration bound", directionOf(was.Bound, now.Bound))
		if gained, lost := supportMovement(was.Bound, now.Bound); gained {
			declarations.gained++
		} else if lost {
			declarations.lost++
		}
		count("declaration verdict", verdictMovementOf(was.Verdict, now.Verdict))
		count("declaration reported time", timeMovementOf(was, now))
		for _, measure := range spaceMeasures {
			named := storageMovementOf(was.Space[measure], now.Space[measure])
			if named == "" {
				continue
			}
			switch named {
			case "gained":
				storage.gained++
			case "lost":
				storage.lost++
			}
			count("storage "+measure, named)
		}
	}
	for key, was := range base.parsed.stmts {
		now := candidate.parsed.stmts[key]
		count("statement bound", directionOf(was.Bound, now.Bound))
		if gained, lost := supportMovement(was.Bound, now.Bound); gained {
			statements.gained++
		} else if lost {
			statements.lost++
		}
	}
	return counts, map[string]gross{
		"declaration bound": declarations,
		"statement bound":   statements,
		"storage row":       storage,
	}, nil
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
