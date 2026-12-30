package main

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
)

// boundClass is the strength one rendered value states.
type boundClass int

const (
	// classAbsent is a row the run did not report at all, which is how a storage
	// measure a declaration does not carry reads.
	classAbsent boundClass = iota
	classUnknown
	classEstablished
	classConditional
	// classCases is a search, which names its two cases and states no single bound.
	classCases
)

// classOf states what one rendered value claims.
func classOf(value string) boundClass {
	switch {
	case value == "":
		return classAbsent
	case value == "unknown":
		return classUnknown
	case caseHeadings[value]:
		return classCases
	case strings.HasSuffix(value, " (conditional)"):
		return classConditional
	default:
		return classEstablished
	}
}

// proved reports whether one rendered value states a bound the analysis proved.
func proved(class boundClass) bool {
	return class == classEstablished || class == classConditional
}

// movementKey names one counted movement: the population a record belongs to and
// the direction it moved in.
type movementKey struct {
	Domain   string
	Movement string
}

// gross holds how many records of one population newly supported a bound and how
// many lost one.
type gross struct{ gained, lost int }

// strengthOf names what class of claim one rendered value makes, in the words the
// report counts movements in.
func strengthOf(class boundClass) string {
	switch class {
	case classAbsent:
		return "absent"
	case classUnknown:
		return "unknown"
	case classCases:
		// A search states two cases and no single bound, so it is named what it is
		// rather than folded into "unknown".
		return "no single bound"
	case classConditional:
		return "conditional"
	default:
		return "established"
	}
}

// directionOf names the movement between two rendered bounds. It never nets: two
// directions that cancel are two movements, and a bound that changed within one
// class is stated as the change it is.
func directionOf(before, after string) string {
	if before == after {
		return ""
	}
	was, now := classOf(before), classOf(after)
	if was == now {
		return "bound changed"
	}
	return strengthOf(was) + " to " + strengthOf(now)
}

// storageMovementOf names the movement of one storage measure, which a proof may
// legitimately start or stop stating. A reported measure never states an empty
// bound, so an empty value is the row the run did not report.
func storageMovementOf(before, after string) string {
	switch {
	case before == "" && after == "":
		return ""
	case before == "":
		return "gained"
	case after == "":
		return "lost"
	default:
		return directionOf(before, after)
	}
}

// supportMovement states whether one record's rendered bound moved into or out of
// a bound the analysis proved. A case heading states no single bound, so it counts
// as no proof on either side.
func supportMovement(before, after string) (gained, lost bool) {
	was, now := proved(classOf(before)), proved(classOf(after))
	return !was && now, was && !now
}

// verdictMovementOf names a budget verdict that moved. It is counted apart from
// the bound, because a verdict compares a bound against a budget and can move
// without the bound moving at all.
func verdictMovementOf(before, after string) string {
	if before == "" || after == "" || before == after {
		return ""
	}
	return before + " to " + after
}

// timeMovementOf names a reported time that changed under a bound that stands
// still. The rendered bound cannot show it: a declaration keeps the same
// expression while its assumptions, dimensions or evidence are restated. Only a
// supported declaration is read, because an unsupported time states nothing.
func timeMovementOf(was, now record) string {
	if was.Bound != now.Bound || !proved(classOf(now.Bound)) || reflect.DeepEqual(was.Time, now.Time) {
		return ""
	}
	return "reported time changed"
}

// sameKeys refuses a comparison whose two sides do not describe the same set. The
// keys carry separators a reader cannot see, so a refusal states the shape of the
// difference rather than quoting one.
func sameKeys(before, after map[string]record) error {
	if len(before) != len(after) {
		return fmt.Errorf("the two revisions describe %d and %d records, so they did not measure the same input",
			len(before), len(after))
	}
	only := 0
	for key := range before {
		if _, ok := after[key]; !ok {
			only++
		}
	}
	if only > 0 {
		return fmt.Errorf("%d record(s) are measured by one revision only, so the two did not measure the same input", only)
	}
	return nil
}

// storageCount states how many declarations of one side carry storage evidence
// and how many rows each measure has. The measures are counted apart from one
// another and never as one figure, because a total would let a gained additional
// row stand beside a lost output row and read as no change.
func storageCount(decls map[string]record) (declarations int, rows map[string]int) {
	rows = map[string]int{}
	for _, declaration := range decls {
		if len(declaration.Space) == 0 {
			continue
		}
		declarations++
		for measure := range declaration.Space {
			rows[measure]++
		}
	}
	return declarations, rows
}

// The reconciliation below is the whole of the comparison: it reads the two
// sides' evidence once and counts every figure the report states, so rendering
// has nothing left to decide. A figure is counted here and nowhere else, and a
// capture that is not a measurement of one input by two revisions returns no
// result at all rather than a partial one.

// measurements are the figures one side states for one corpus group, in the order
// columnHeadings names them.
type measurements []int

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

// measure counts one side's evidence for one group, in the order columnHeadings
// names it. The declaration figures are the check report's own counts, and the
// statement and storage figures are the explain output of the same run read
// against that report.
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

// comparison is one reconciled pair of revisions: every figure the report states,
// counted and checked, with the provenance it is stated over.
type comparison struct {
	settings     settings
	fingerprints []string
	tool         toolState
	// pinned states whether the toolchain and platform are the ones the baseline
	// was recorded on, and dirty whether Git reported changes over the tool's own
	// sources. Both qualify the figures rather than change them.
	pinned bool
	dirty  bool
	// rows are the measurement table's lines, group by group and then for all
	// groups together.
	rows []measurementRow
	// commands are the command table's lines, and gross and movements the two
	// counted tables' lines. Each counted line holds one figure per group and
	// their total, so no column is added up while the report is written.
	commands  []commandRow
	gross     []countRow
	movements []countRow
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

// measurementRow is one line of the measurement table: the group and the side it
// states, and the figures in the order columnHeadings names them.
type measurementRow struct {
	group   string
	side    string
	figures measurements
}

// commandRow is one line of the command table: one command's exit status on each
// side and whether the two revisions produced the same output.
type commandRow struct {
	group         string
	command       string
	baseExit      int
	candidateExit int
	stdoutEqual   bool
	stderrEqual   bool
}

// countRow is one line of a counted table: the population and the movement it
// names, one figure per group in the order corpusGroups lists them, and their
// total. Gains and losses are never netted, so a line states one direction only.
type countRow struct {
	domain   string
	movement string
	perGroup []int
	total    int
}

// The two commands every group runs, named as the command table names them.
const (
	checkCommand   = "check --package --json --max-time=constant"
	explainCommand = "explain --package"
)

// The two directions the gross table counts a population in.
const (
	newlySupported = "newly supported"
	lostMovement   = "lost"
)

// reconcile reads one capture directory and counts every figure the report states.
// It is the one path the command and the tests take, so a figure is counted the
// same way wherever it is read.
func reconcile(s settings) (comparison, error) {
	base, err := load(s.capture, s.base)
	if err != nil {
		return comparison{}, fmt.Errorf("base %s: %w", s.base, err)
	}
	candidate, err := load(s.capture, s.candidate)
	if err != nil {
		return comparison{}, fmt.Errorf("candidate %s: %w", s.candidate, err)
	}
	if err := sameCorpus(base, candidate); err != nil {
		return comparison{}, err
	}
	fingerprints, err := loadFingerprints(s.capture)
	if err != nil {
		return comparison{}, err
	}
	if len(fingerprints) != len(corpusGroups) {
		return comparison{}, errors.New("the capture states no input fingerprint for every group")
	}
	tool, err := loadToolState(filepath.Join(s.capture, toolStateFile))
	if err != nil {
		return comparison{}, err
	}
	out := comparison{
		settings: s, fingerprints: fingerprints, tool: tool,
		pinned: s.goVersion == baselineGo && s.platform == baselinePlatform,
		dirty:  tool.state == "dirty",
	}
	totals := [2]measurements{blank(), blank()}
	counted := make([]map[movementKey]int, len(corpusGroups))
	gains := make([]map[string]gross, len(corpusGroups))
	for index, group := range corpusGroups {
		was, now := measure(base[index]), measure(candidate[index])
		out.rows = append(out.rows,
			measurementRow{group: group, side: "base", figures: was},
			measurementRow{group: group, side: "candidate", figures: now},
			measurementRow{group: group, side: "net", figures: subtract(now, was)})
		accumulate(&totals[0], was)
		accumulate(&totals[1], now)
		out.commands = append(out.commands, commandRows(group, base[index], candidate[index])...)
		moved, supported, err := movements(base[index], candidate[index])
		if err != nil {
			return comparison{}, fmt.Errorf("%s: %w", group, err)
		}
		counted[index], gains[index] = moved, supported
	}
	out.rows = append(out.rows,
		measurementRow{group: "all groups", side: "base", figures: totals[0]},
		measurementRow{group: "all groups", side: "candidate", figures: totals[1]},
		measurementRow{group: "all groups", side: "net", figures: subtract(totals[1], totals[0])})
	out.gross = grossRows(gains)
	out.movements = movementRows(counted)
	return out, nil
}

// commandRows states one group's two commands. No total exit is stated: the groups
// are separate invocations, and a sum of their statuses would be a figure no run
// produced.
func commandRows(group string, was, now evidence) []commandRow {
	return []commandRow{
		{group: group, command: checkCommand,
			baseExit: was.checkExit, candidateExit: now.checkExit,
			stdoutEqual: was.check.Stdout == now.check.Stdout,
			stderrEqual: was.check.Stderr == now.check.Stderr},
		{group: group, command: explainCommand,
			baseExit: was.explainExit, candidateExit: now.explainExit,
			stdoutEqual: was.explain.Stdout == now.explain.Stdout,
			stderrEqual: was.explain.Stderr == now.explain.Stderr},
	}
}

// grossDomains are the populations the report states newly supported and lost
// totals for, in the order it lists them.
var grossDomains = []string{"declaration bound", "statement bound", "storage row"}

// grossRows states every population's newly supported and lost figures, for each
// group and for all groups together, zeros included. The figures are counted from
// the matched records themselves and are not the difference of any two totals, so
// a population that gained and lost the same number states both.
func grossRows(counted []map[string]gross) []countRow {
	rows := make([]countRow, 0, 2*len(grossDomains))
	for _, domain := range grossDomains {
		gained := countRow{domain: domain, movement: newlySupported, perGroup: make([]int, len(counted))}
		lost := countRow{domain: domain, movement: lostMovement, perGroup: make([]int, len(counted))}
		for index, gains := range counted {
			gained.perGroup[index] = gains[domain].gained
			lost.perGroup[index] = gains[domain].lost
			gained.total += gained.perGroup[index]
			lost.total += lost.perGroup[index]
		}
		rows = append(rows, gained, lost)
	}
	return rows
}

// movementRows states every movement between the two revisions, ordered by the
// population it moved in and the direction it moved, with one figure per group and
// their total. A pair of revisions that measured identically still states one zero
// row, because a missing row would read as a figure the reconciliation did not
// reach.
func movementRows(counted []map[movementKey]int) []countRow {
	seen := map[movementKey]bool{}
	for _, counts := range counted {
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
	rows := make([]countRow, 0, len(sorted))
	for _, key := range sorted {
		row := countRow{domain: key.Domain, movement: key.Movement,
			perGroup: make([]int, len(counted))}
		for index, counts := range counted {
			row.perGroup[index] = counts[key]
			row.total += row.perGroup[index]
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		rows = append(rows, countRow{domain: "none", movement: "no movement",
			perGroup: make([]int, len(counted))})
	}
	return rows
}
