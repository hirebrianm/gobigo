package main

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/hirebrianm/gobigo/internal/checkreport"
	"github.com/hirebrianm/gobigo/internal/report"
)

// The explain run prints a model note, one "Package files in" header per
// directory followed by every file that directory loaded, one section per
// selected file, and then the results of each section. Indentation is what gives
// a row its meaning, so every rule here counts leading spaces exactly and says
// nothing about text it cannot place.
//
// The check report is the only source of identity. A declaration is named by the
// file, the receiver-qualified name and the physical line the report states, and
// it carries the verdict and the whole reported time; explain is read against
// that index, never the other way round. A header the index does not hold, holds
// twice, or never reaches is a run this tool refuses rather than a record it
// invents, because a figure the report never decided would be a figure nobody
// measured.

const (
	// notePrefix introduces the model note, whose continuation lines are indented.
	notePrefix = "Note:"
	// groupPrefix introduces the list of every file one directory loaded.
	groupPrefix = "Package files in "
	// groupBreak is the whole of that introduction when the directory it names does
	// not fit the column the report wraps at. A wrap never breaks a word and the
	// directory is the header's last word, so the line before it ends at "in" and
	// carries no trailing space: the two forms together are every shape the header's
	// first line can take.
	groupBreak = "Package files in"
	// limitationsLabel ends a context file's own header, however the header
	// wrapped. A context file states what its evidence could not establish and no
	// result, so it opens no section.
	limitationsLabel = "analyzed with limitations:"
	// invocationSuffix is what a storage row appends to its measure.
	invocationSuffix = " per invocation"
	// conditionalSuffix marks a bound the analysis proved under stated assumptions,
	// and is the whole of the marking one bound carries.
	conditionalSuffix = " (conditional)"
	// unknownLabel is what a declaration or a statement states when no evidence
	// reached a bound. A storage measure states no such word, because a measure the
	// analysis did not prove is not reported at all.
	unknownLabel = "unknown"
	// spaceEvidenceLabel is the row that closes one declaration's storage block.
	spaceEvidenceLabel = "space evidence"
	// additionalLabel and outputLabel are the working pair every storage block opens
	// with, in that order.
	additionalLabel = "additional space"
	outputLabel     = "output space"
	// storageDepth is how many spaces one row of a declaration's own results carries.
	storageDepth = 4
	// evidenceDetailDepth is how many spaces one clause of a storage block's evidence
	// carries: the renderer puts a clause four spaces under the row it belongs to.
	evidenceDetailDepth = 8
)

// spaceMeasures are the storage measures a declaration's rows are labelled
// with. The first two are the ones the measurement baseline counts; the rest are
// tracked as well, because a measure that appears must not disappear.
var spaceMeasures = []string{
	"additional space",
	"output space",
	"cumulative allocation",
	"total space",
	"stack space",
}

var (
	// declarationHeader is a function or method result. Its label is the name the
	// source gave it, receiver included, and it carries the same "func " the check
	// report puts in a finding's name, so the two agree without rewriting.
	declarationHeader = regexp.MustCompile(`^  (func .*), line ([0-9]+): (.*)$`)
	// statementHeader is a statement result at exactly four leading spaces, the
	// depth of a statement of a declaration body. A statement inside a closure sits
	// deeper; a statement inside a loop or a branch of the body does not.
	statementHeader = regexp.MustCompile(`^    statement, line ([0-9]+):([0-9]+): (.*)$`)
	// spaceHeader is one storage measure row at exactly four leading spaces.
	spaceHeader = regexp.MustCompile(`^    (` + strings.Join(spaceMeasures, "|") + `): (.*)$`)
	// spaceEvidenceHeader closes one storage block at exactly four leading spaces.
	// The renderer puts a single evidence clause on the label's own line and each
	// further clause on the line beneath it, so both forms are the one header.
	spaceEvidenceHeader = regexp.MustCompile(`^    ` + spaceEvidenceLabel + `:( .*)?$`)
	// storageLabel is a row of the shape every storage measure has: four spaces, a
	// label of any spelling, a colon and the text after it. The label is not restricted
	// to the measures the analysis states, because a row under a label no proof names
	// is exactly what has to be caught; what tells such a row from prose is read
	// beside this shape, in isUnknownStorage.
	storageLabel = regexp.MustCompile(`^    ([^:]+): (.*)$`)
	// resultRow is one result of a target: the kinds that sit below a declaration's
	// own header, at whatever depth the target they belong to is nested in. A
	// declaration's own header sits at two spaces and names a declaration, so a
	// header of this shape opens no storage block of the declaration and ends the
	// eligibility of the one above it.
	resultRow = regexp.MustCompile(`^ *(?:statement|expression|closure|function), line [0-9]+:[0-9]+:`)
)

// caseHeadings are the two results that name cases instead of one bound.
var caseHeadings = map[string]bool{
	"two conditional cases": true,
	"two established cases": true,
}

// record is one measured item: its identity within a group and the bound the run
// rendered for it. A declaration additionally carries the budget verdict, which a
// bound never states, the whole reported time the verdict was reached from, and
// the storage measures reported under it. The verdict and the time are the
// check report's own, because a bound the run rendered is a rendering and not the
// measurement behind it.
type record struct {
	Identity string
	Bound    string
	Verdict  string
	Time     checkreport.Time
	Space    map[string]string
}

// explainRun is one explain run, read against the check report that came from
// the same invocation.
type explainRun struct {
	// decls and stmts are keyed by identity, so a duplicate cannot hide.
	decls map[string]record
	stmts map[string]record
}

// parseExplain reads one explain run against the check report of the same
// invocation. Nothing is inferred: a row that cannot be placed, a repeated
// section, a file list the report does not carry, a header the report does not
// evaluate, or a bound no result renders is an error, and the whole run is
// refused.
func parseExplain(stdout []byte, decoded checkreport.Report) (explainRun, error) {
	inventory, err := indexReport(decoded)
	if err != nil {
		return explainRun{}, err
	}
	parse := parser{
		inventory: inventory,
		run:       explainRun{decls: map[string]record{}, stmts: map[string]record{}},
		seen:      map[string]bool{},
	}
	lines := splitLines(stdout)
	for index := 0; index < len(lines); index++ {
		line := lines[index]
		if line == "" {
			continue
		}
		if leading(line) > 0 {
			// Storage stands only under a named declaration and only at the depth its
			// own rows carry, so a row of that shape at any other depth is a block the
			// run moved rather than prose. It is refused here, before any line is
			// skipped, because reading it as prose would let the measures it states
			// vanish without a word.
			if misplacedStorage(line) {
				return explainRun{}, fmt.Errorf("the run states %q at a depth no storage row renders, "+
					"and storage stands only under a named declaration", strings.TrimSpace(line))
			}
			// A measured row means something only inside the section of the file it
			// was reported under, so one outside any section is a row whose evidence
			// is nobody's. The run opens with its note, before any file, and a
			// directory header and a limitations header consume the lines beneath
			// them, so an indented line left here is the note's continuation or a
			// row the run moved out of its section.
			if parse.file == "" {
				switch {
				case storageLabelOf(line) != "", isUnknownStorage(line):
					return explainRun{}, fmt.Errorf("the run states %q outside every selected section, "+
						"and storage stands only under a named declaration", strings.TrimSpace(line))
				case measured(line), resultRow.MatchString(line):
					return explainRun{}, fmt.Errorf("the measured row %q sits outside every selected section",
						strings.TrimSpace(line))
				}
				continue
			}
			if err := parse.readRow(parse.file, line, lines, &index); err != nil {
				return explainRun{}, err
			}
			continue
		}
		if err := parse.readHeader(line, lines, &index); err != nil {
			return explainRun{}, err
		}
	}
	if err := parse.coverage(); err != nil {
		return explainRun{}, err
	}
	return parse.run, nil
}

// solitaryMeasures are the storage measures one proof states at most one of. The
// recursion proofs state a stack measure where the sum proofs state a total, and
// the clone and buffer proofs state a cumulative allocation, so two of them under
// one declaration is a shape no proof renders.
var solitaryMeasures = []string{"total space", "stack space", "cumulative allocation"}

// parser holds the state of one explain run while it is read. Everything it
// judges a line against comes from the check report; the only state it keeps is
// how far into that report it has reached and what it has read so far.
type parser struct {
	inventory inventory
	run       explainRun
	// cursor is how far into the report's file list the group headers have reached.
	cursor int
	// dir is the directory of the package the run last stated, empty before the
	// first package header. A section and a limitations header both belong to the
	// package that loaded their file, so a header outside that package states a
	// file no package the run read loaded.
	dir string
	// seen names the files the run has stated once, whether a selected file's
	// section or a context file's limitations, so either one twice is a run this
	// tool refuses.
	seen map[string]bool
	// file is the raw path of the selected file the indented rows belong to, empty
	// outside a section. The run prints the escaped display path, but the rows are
	// matched against the report's own raw paths, so the raw path is what is held.
	file string
	// owner is the declaration a storage row belongs to.
	owner string
	// sealed says the owner's storage block reached the evidence that closes it, so
	// no further row under that declaration is one of its storage rows.
	sealed bool
	// nested says the run read a result of a target below the owner's header, at
	// whatever depth its target is nested in. The renderer states the storage block
	// before those results, so one after them belongs to no block of the declaration.
	nested bool
}

// readHeader reads one column-zero line, which opens a section, states one
// directory's file list, states a context file's limitations, or is none of
// those and ends the run.
func (parse *parser) readHeader(line string, lines []string, index *int) error {
	parse.file = ""
	parse.owner = ""
	parse.sealed = false
	parse.nested = false
	switch {
	case strings.HasPrefix(line, notePrefix):
		return nil
	case line == groupBreak, strings.HasPrefix(line, groupPrefix):
		return parse.group(line, lines, index)
	}
	// The run prints the display path, which is the report's own path with its
	// control characters escaped, so a section resolves to the file the report
	// lists rather than to the text alone.
	if listed, ok := parse.inventory.atDisplay[line]; ok {
		return parse.section(line, listed)
	}
	return parse.limitations(line, lines, index)
}

// section opens one selected file's section. The section belongs to the package
// that loaded the file, so one before any package header, or under a package that
// did not load the file, names a file the run has no directory for.
func (parse *parser) section(line string, listed checkreport.File) error {
	if !listed.Selected {
		return fmt.Errorf("the run reports a section for %q, which the check report lists as context only", line)
	}
	if parse.dir == "" {
		return fmt.Errorf("the run reports a section for %q before it states any package", line)
	}
	if parse.dir != path.Dir(listed.Path) {
		return fmt.Errorf("the run reports a section for %q, which the package %q does not load",
			line, parse.dir)
	}
	if parse.seen[listed.Path] {
		return fmt.Errorf("the run reports more than one section for %q", line)
	}
	parse.seen[listed.Path] = true
	parse.file = listed.Path
	return nil
}

// group verifies one "Package files in" header and the file list under it against
// the files the check report lists for that directory.
func (parse *parser) group(line string, lines []string, index *int) error {
	// Both the header and every path under it wrap at the column margin without
	// breaking a word, so the header runs to the last column-zero line before the
	// list and the list runs to the last indented line before the next
	// column-zero line. Nothing is un-wrapped to recover a path: the lines are
	// compared against the ones the report's own paths render into.
	header := []string{line}
	for *index+1 < len(lines) && lines[*index+1] != "" && leading(lines[*index+1]) == 0 {
		*index++
		header = append(header, lines[*index])
	}
	listed := []string{}
	for *index+1 < len(lines) && lines[*index+1] != "" && leading(lines[*index+1]) > 0 {
		*index++
		listed = append(listed, lines[*index])
	}
	dir, files, err := parse.directory()
	if err != nil {
		return err
	}
	parse.dir = dir
	want := report.WrapUnder("", groupPrefix+report.Escape(dir)+":")
	if got := strings.Join(header, "\n"); got != want {
		return fmt.Errorf("the run states its files under %q, which is not the directory %q the check report "+
			"lists them in", strings.Join(header, " "), dir)
	}
	printed := 0
	for position, file := range files {
		rendered := strings.Split(report.Wrap("  ", report.Escape(file.Path)), "\n")
		if printed+len(rendered) > len(listed) {
			// The list ran out while a file of the package still had lines to render,
			// so the run names fewer members than the directory loaded.
			return fmt.Errorf("the run's list under %q ends before the %d file(s) the check report states for it",
				dir, len(files))
		}
		if !slices.Equal(listed[printed:printed+len(rendered)], rendered) {
			return fmt.Errorf("the run lists %q at position %d of %q, and the check report lists %q there",
				listed[printed], position+1, dir, file.Path)
		}
		printed += len(rendered)
	}
	if printed != len(listed) {
		// Every file the report lists was matched in order, so what remains is a
		// member the report does not carry: a path stated twice, or one of no package.
		return fmt.Errorf("the run lists %q under %q beyond the files the check report lists there",
			listed[printed], dir)
	}
	return nil
}

// directory names the directory the run is about to report and the files the
// check report lists for it, in load order, and steps past them. One directory is
// one group of the run and one contiguous run of the report's list, because a
// group is a physical directory and the report lists what each directory loaded.
func (parse *parser) directory() (string, []checkreport.File, error) {
	listed := parse.inventory.files
	if parse.cursor >= len(listed) {
		return "", nil, fmt.Errorf("the run states a package beyond the %d file(s) the check report lists",
			len(listed))
	}
	dir := path.Dir(listed[parse.cursor].Path)
	end := parse.cursor
	for end < len(listed) && path.Dir(listed[end].Path) == dir {
		end++
	}
	files := listed[parse.cursor:end]
	parse.cursor = end
	return dir, files, nil
}

// limitations reads one context file's limitations header. A context file states
// what its evidence could not establish and no result, so it opens no section,
// and one with nothing to state is silent. The header wraps at the column margin
// without breaking a word, so the block is read whole and matched against the
// wrapped header the inventory holds for each context file, which is what tells
// the pieces apart without guessing where the wrap fell.
func (parse *parser) limitations(line string, lines []string, index *int) error {
	block := []string{line}
	for *index+1 < len(lines) && lines[*index+1] != "" && leading(lines[*index+1]) == 0 {
		*index++
		block = append(block, lines[*index])
	}
	if parse.dir == "" {
		return fmt.Errorf("the run reports the limitations of %q before it states any package", line)
	}
	// The block is matched against the wrapped header the inventory holds for each
	// context file, so a context file of the active package is the only file a
	// header can belong to and a wrap this tool did not produce is not read as one
	// it did.
	file, listed := parse.inventory.atLimitations[strings.Join(block, "\n")]
	if !listed || path.Dir(file.Path) != parse.dir {
		return fmt.Errorf("the run reports %q, which is neither a listed file nor a limitations header", line)
	}
	if parse.seen[file.Path] {
		return fmt.Errorf("the run states the limitations of %q more than once", file.Path)
	}
	parse.seen[file.Path] = true
	return nil
}

// coverage states the whole run against the report it came from: every selected
// file needs a section, every file of the report needs to have been listed by a
// group, and every declaration the report evaluated needs a header. A check the
// two sides leave in either direction means the two describe different runs.
func (parse *parser) coverage() error {
	listed := parse.inventory.files
	missing := []string{}
	for _, file := range listed {
		if file.Selected && !parse.seen[file.Path] {
			missing = append(missing, file.Path)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("the run reports no section for %d selected file(s), the first %q", len(missing), missing[0])
	}
	if parse.cursor != len(listed) {
		return fmt.Errorf("the run lists %d file(s) the check report does not state in any package",
			len(listed)-parse.cursor)
	}
	for _, finding := range parse.inventory.findings {
		if _, ok := parse.run.decls[declarationKey(finding.File, finding.Name, finding.Line)]; !ok {
			return fmt.Errorf("the check report evaluates %q at %s line %d, which explain reports no header for",
				finding.Name, finding.File, finding.Line)
		}
	}
	return nil
}

// readRow places one indented result row under its file. The index is the position
// of that row, and a method may leave it further on when the row opens a block of
// its own, which the loop then steps past.
func (parse *parser) readRow(file, line string, lines []string, index *int) error {
	// A result of a target inside the body has begun, whatever kind it is, and the
	// renderer states every storage block of the declaration before those.
	if resultRow.MatchString(line) {
		parse.nested = true
	}
	if found := declarationHeader.FindStringSubmatch(line); found != nil {
		return parse.declaration(file, found)
	}
	if found := statementHeader.FindStringSubmatch(line); found != nil {
		return parse.statement(file, found)
	}
	if found := spaceHeader.FindStringSubmatch(line); found != nil {
		return parse.block(file, found, lines, index)
	}
	if spaceEvidenceHeader.MatchString(line) {
		if parse.owner == "" {
			return fmt.Errorf("the %s row under %s has no declaration above it", spaceEvidenceLabel, file)
		}
		return fmt.Errorf("%s states %q beside no storage row, so the rows it rests on were dropped",
			parse.run.decls[parse.owner].Identity, spaceEvidenceLabel)
	}
	if isMalformed(line) {
		return fmt.Errorf("the measured header under %s is malformed: %q", file, strings.TrimSpace(line))
	}
	if isUnknownStorage(line) {
		return fmt.Errorf("the run states %q under %s, and the analysis states no such measure",
			strings.TrimSpace(line), file)
	}
	return nil
}

// block reads one declaration's storage rows, which the renderer states as one
// block: the working pair, then at most one measure that excludes the others, then
// the evidence every measure of the block rests on, which closes it. The rows are
// read here and now and adjacent to one another, so a pair that never arrived, a
// measure two proofs exclude stated twice, and a block that reached another result
// or its end without that evidence are each refused where the run states them. The
// index is left on the last line the block consumed.
func (parse *parser) block(file string, found []string, lines []string, index *int) error {
	if err := parse.space(file, found); err != nil {
		return err
	}
	identity := parse.run.decls[parse.owner].Identity
	if found[1] != additionalLabel {
		if slices.Contains(solitaryMeasures, found[1]) {
			return fmt.Errorf("%s states %s with no additional or output space, "+
				"which every storage block opens with", identity, found[1])
		}
		return fmt.Errorf("%s states %s out of the order a storage block holds its measures in",
			identity, found[1])
	}
	label, row := parse.next(lines, index)
	if label != outputLabel {
		return parse.cut(file, lines, index,
			fmt.Errorf("%s states additional space without output space, or the reverse", identity))
	}
	if err := parse.space(file, row); err != nil {
		return err
	}
	*index++
	if label, row := parse.next(lines, index); slices.Contains(solitaryMeasures, label) {
		if err := parse.space(file, row); err != nil {
			return err
		}
		*index++
		if second, _ := parse.next(lines, index); slices.Contains(solitaryMeasures, second) {
			return fmt.Errorf("%s states %s and %s together, which no proof states", identity, label, second)
		}
	}
	return parse.evidence(file, lines, index)
}

// evidence reads the row that closes the storage block the caller has read. The
// renderer puts a single clause on the label's own line and each further clause on
// the line beneath it, at the depth a clause carries, so one of the two forms is
// the whole of what the block may hold. The index is left on the last line consumed.
func (parse *parser) evidence(file string, lines []string, index *int) error {
	identity := parse.run.decls[parse.owner].Identity
	if *index+1 >= len(lines) || !spaceEvidenceHeader.MatchString(lines[*index+1]) {
		return parse.cut(file, lines, index, fmt.Errorf(
			"%s states its storage rows and no %q, which closes every storage block", identity, spaceEvidenceLabel))
	}
	*index++
	header := spaceEvidenceHeader.FindStringSubmatch(lines[*index])
	if strings.TrimSpace(header[1]) != "" {
		parse.sealed = true
		return nil
	}
	// A detail line of nothing but whitespace states no clause, so the block needs
	// one line beneath the label that actually holds text.
	clause := false
	for *index+1 < len(lines) && evidenceDetail(lines[*index+1]) {
		*index++
		clause = clause || strings.TrimSpace(lines[*index]) != ""
	}
	if !clause {
		return fmt.Errorf("%s states %q with no clause beneath it, and the block it closes always holds one",
			identity, spaceEvidenceLabel)
	}
	parse.sealed = true
	return nil
}

// next states the label of the storage row the line after the one the index holds
// carries, together with that row, and steps no further.
func (parse *parser) next(lines []string, index *int) (string, []string) {
	if *index+1 >= len(lines) {
		return "", nil
	}
	if found := spaceHeader.FindStringSubmatch(lines[*index+1]); found != nil {
		return found[1], found
	}
	return "", nil
}

// cut refuses a storage block another result cut short, and states the block's own
// shortfall when no result did. The renderer states the block whole, so a result
// between its rows or after them is a run this tool refuses rather than a record it
// reads, and a malformed header the block ends at is refused where it stands.
func (parse *parser) cut(file string, lines []string, index *int, shortfall error) error {
	if *index+1 < len(lines) {
		next := strings.TrimSpace(lines[*index+1])
		if resultRow.MatchString(lines[*index+1]) {
			return fmt.Errorf("the storage block of %s is left open and the run states %q beside it",
				parse.run.decls[parse.owner].Identity, next)
		}
		if isMalformed(lines[*index+1]) {
			return fmt.Errorf("the measured header under %s is malformed: %q", file, next)
		}
		if isUnknownStorage(lines[*index+1]) {
			return fmt.Errorf("the run states %q inside the storage block of %s, and the analysis states "+
				"no such measure", next, parse.run.decls[parse.owner].Identity)
		}
	}
	return shortfall
}

// storageLabelOf names the storage row one line opens by its label alone: the
// measure it states, spaceEvidenceLabel for the row that closes a block, and "" for
// any other label. The label is compared whole, so prose that merely opens with one
// is no row; the depth and the bound are separate questions and are not read here.
func storageLabelOf(line string) string {
	label, _, _ := strings.Cut(strings.TrimLeft(line, " "), ":")
	switch {
	case slices.Contains(spaceMeasures, label):
		return label
	case label == spaceEvidenceLabel:
		return spaceEvidenceLabel
	}
	return ""
}

// misplacedStorage reports whether one line opens a storage measure, or the evidence
// that closes a storage block, at a depth no storage row renders at. Storage stands
// only under a named declaration and only beside its own rows, so a row of that shape
// anywhere else is a block the run moved and not prose, whatever it goes on to state.
func misplacedStorage(line string) bool {
	return leading(line) != storageDepth && storageLabelOf(line) != ""
}

// evidenceDetail reports whether one line is a clause of the evidence a storage block
// rests on: a line at the depth the renderer puts those clauses at, and not a row of a
// storage measure's shape, which no clause of a block swallows.
func evidenceDetail(line string) bool {
	return leading(line) == evidenceDetailDepth && !misplacedStorage(line)
}

// isUnknownStorage reports whether a row no header accepted has the shape of a
// storage measure: a row at the depth measures render at, a label of any spelling,
// one rendered relation, and the scope every measure states. The scope is the whole
// of the difference from prose, which a search states as "best: Θ(1), a match at
// the front ends the scan ..." and which never closes on that scope. A row deeper
// than the measures is the text of a nested target, and a row carrying no scope
// states a figure over no stated scope, so neither is a measure this tool reads.
func isUnknownStorage(line string) bool {
	if leading(line) != storageDepth {
		return false
	}
	found := storageLabel.FindStringSubmatch(line)
	if found == nil {
		return false
	}
	scoped, perInvocation := strings.CutSuffix(found[2], invocationSuffix)
	return perInvocation && validBound(scoped)
}

// declaration reads one function or method result and holds it to the finding the
// check report states for that same declaration. The report names it, decided it
// and measured it, so the header contributes nothing but the bound it rendered
// and the storage rows beneath it.
func (parse *parser) declaration(file string, found []string) error {
	// A position is a place in a file, and a file has no line zero.
	number, err := strconv.Atoi(found[2])
	if err != nil || number <= 0 {
		return fmt.Errorf("the declaration %q at %s states no line number", found[1], file)
	}
	// A declaration states a relation, the word for a bound no evidence reached, or
	// the two cases a search names in place of one bound. The last belongs to a
	// named declaration and to no other target: analysis.Result.Cases returns a pair
	// only for a named declaration whose single time bound is unknown.
	if !validBound(found[3]) && found[3] != unknownLabel && !caseHeadings[found[3]] {
		return fmt.Errorf("the declaration %q at %s line %d states the bound %q, which no result renders",
			found[1], file, number, found[3])
	}
	key := declarationKey(file, found[1], number)
	finding, evaluated := parse.inventory.atKey[key]
	if !evaluated {
		return fmt.Errorf("explain reports %q, which the check report does not evaluate",
			fmt.Sprintf("%s:%d %s", file, number, found[1]))
	}
	if _, twice := parse.run.decls[key]; twice {
		return fmt.Errorf("the declaration %q at %s line %d is reported twice", found[1], file, number)
	}
	// The rendered bound is the report's own time as text, so the two are compared
	// as text and nothing is re-derived from the expression.
	want := renderBound(finding.Time)
	if caseHeadings[found[3]] {
		// A search names its two cases and states no single bound, so the report's
		// own time must state the same thing in its own words. A supported time
		// beside a case heading would be two answers to one question, and one of
		// them would be wrong.
		if want != unknownLabel {
			return fmt.Errorf("%q at %s line %d is bound %s in the check report and a case heading in explain",
				finding.Name, finding.File, finding.Line, want)
		}
	} else if want != found[3] {
		return fmt.Errorf("%q at %s line %d is bound %s in the check report and %s in explain",
			finding.Name, finding.File, finding.Line, want, found[3])
	}
	parse.run.decls[key] = record{
		Identity: fmt.Sprintf("%s:%d %s", file, number, found[1]),
		Bound:    found[3],
		Verdict:  finding.Verdict,
		Time:     finding.Time,
		Space:    map[string]string{},
	}
	parse.owner = key
	parse.sealed = false
	parse.nested = false
	return nil
}

// statement reads one statement result.
func (parse *parser) statement(file string, found []string) error {
	line, lineErr := strconv.Atoi(found[1])
	column, columnErr := strconv.Atoi(found[2])
	if lineErr != nil || columnErr != nil || line <= 0 || column <= 0 {
		return fmt.Errorf("the statement under %s states no position", file)
	}
	// A statement states a relation or the word for a bound no evidence reached.
	// The two case headings are no statement's: a search names its cases at its own
	// declaration, and a statement of its body carries the bound of that statement.
	if !validBound(found[3]) && found[3] != unknownLabel {
		return fmt.Errorf("the statement under %s line %d column %d states the bound %q, which no result renders",
			file, line, column, found[3])
	}
	key := statementKey(file, line, column)
	if _, twice := parse.run.stmts[key]; twice {
		return fmt.Errorf("the statement at %s line %d column %d is reported twice", file, line, column)
	}
	parse.run.stmts[key] = record{
		Identity: fmt.Sprintf("%s:%d:%d", file, line, column),
		Bound:    found[3],
	}
	return nil
}

// eligible reports whether the declaration the run last named may still carry a
// storage row. The renderer states one declaration's block before the results of
// its body and closes it with the evidence it rests on, so a row that follows
// either is a block the run moved and not a measure that declaration states.
func (parse *parser) eligible(measure string) error {
	if parse.owner == "" {
		return fmt.Errorf("the %s row has no declaration above it", measure)
	}
	identity := parse.run.decls[parse.owner].Identity
	switch {
	case parse.sealed:
		return fmt.Errorf("the run states the %s row after the %q row that closed the storage block of %s",
			measure, spaceEvidenceLabel, identity)
	case parse.nested:
		return fmt.Errorf("the run states the %s row of %s after the results of the body it belongs to",
			measure, identity)
	}
	return nil
}

// space reads one storage measure row and keeps its value under the declaration
// it was reported beneath.
func (parse *parser) space(file string, found []string) error {
	if err := parse.eligible(found[1]); err != nil {
		return err
	}
	value, perInvocation := strings.CutSuffix(found[2], invocationSuffix)
	if !perInvocation {
		// The suffix is what says the figure is one invocation's, so a row without
		// it states a figure over no stated scope.
		return fmt.Errorf("the %s row under %s states %q, which no measure states per invocation",
			found[1], file, found[2])
	}
	if class := classOf(value); class != classEstablished && class != classConditional {
		// A storage proof states a bound it proved, so an unknown or a pair of cases
		// here would be a measure the analysis never supported.
		return fmt.Errorf("the %s row under %s states %q, and no supported storage measure states that",
			found[1], file, value)
	}
	if !validBound(value) {
		return fmt.Errorf("the %s row under %s states the bound %q, which no measure renders",
			found[1], file, value)
	}
	declaration := parse.run.decls[parse.owner]
	if _, twice := declaration.Space[found[1]]; twice {
		return fmt.Errorf("the %s row of %s is reported twice", found[1], declaration.Identity)
	}
	// The measures are held in a map the run already owns, so the row is kept where
	// the declaration stands and nothing is written back.
	declaration.Space[found[1]] = value
	return nil
}

// measured reports whether an indented line opens a measured row at the depth
// this measurement reads: a declaration, a statement or a storage measure. The
// prose a result explains itself with is not a row, and a row at any other depth
// belongs to a nested target this measurement does not count.
func measured(line string) bool {
	switch leading(line) {
	case 2:
		trimmed := strings.TrimPrefix(line, "  ")
		return strings.HasPrefix(trimmed, "func ") && strings.Contains(trimmed, ", line ")
	case 4:
		return strings.HasPrefix(strings.TrimPrefix(line, "    "), "statement, line ") ||
			storageLabelOf(line) != ""
	}
	return false
}

// isMalformed reports whether a measured row is one the regular expressions did
// not accept.
func isMalformed(line string) bool {
	if !measured(line) {
		return false
	}
	return !declarationHeader.MatchString(line) && !statementHeader.MatchString(line) &&
		!spaceHeader.MatchString(line) && !spaceEvidenceHeader.MatchString(line)
}

// validBound reports whether text is one bound a result renders: a single Θ(...)
// or O(...) over one expression, carrying at most the one conditional marking.
// Nothing inside the relation is read, so the check is the shape of the whole text
// and not the mathematics of the expression: the outer parentheses balance, they
// close at the end of the text, and what they hold is not blank. Nested relations
// are expressions of their own and pass on that shape alone.
func validBound(text string) bool {
	// The one marking is cut once, so a bound carrying it twice leaves text behind
	// the relation and balanced reports it.
	expression, _ := strings.CutSuffix(text, conditionalSuffix)
	// The relation is a multi-byte rune, so the expression is cut at the parenthesis
	// rather than at a fixed offset.
	open := strings.IndexByte(expression, '(')
	if open < 1 || (expression[:open] != "Θ" && expression[:open] != "O") {
		return false
	}
	if !balanced(expression) {
		return false
	}
	// An empty relation states a bound over nothing, so it is not a bound at all.
	return strings.TrimSpace(expression[open+1:len(expression)-1]) != ""
}

// balanced reports whether text is one relation whose parentheses close at the end
// of the text. A parenthesis is one byte in UTF-8 and never part of a multi-byte
// rune, so the text is walked by byte and needs no accounting for the relation.
func balanced(text string) bool {
	depth := 0
	for index := 0; index < len(text); index++ {
		switch text[index] {
		case '(':
			depth++
		case ')':
			if depth == 0 {
				return false
			}
			depth--
			if depth == 0 {
				return index == len(text)-1
			}
		}
	}
	return false
}

// splitLines splits one captured stream into its lines, dropping the final empty
// piece a trailing newline leaves.
func splitLines(stdout []byte) []string {
	return strings.Split(strings.TrimSuffix(string(stdout), "\n"), "\n")
}

// leading counts the spaces a line begins with. Nothing GoBigO prints is indented
// with a tab, so a tab here is part of the text and not of the depth.
func leading(line string) int {
	count := 0
	for count < len(line) && line[count] == ' ' {
		count++
	}
	return count
}

// declarationKey is one declaration's identity across a run.
func declarationKey(file, name string, line int) string {
	return file + "\x00" + name + "\x00" + strconv.Itoa(line)
}

// statementKey is one statement's identity across a run.
func statementKey(file string, line, column int) string {
	return file + "\x00" + strconv.Itoa(line) + "\x00" + strconv.Itoa(column)
}

// inventory is what one check report says about the run its explain output
// describes: every file it loaded, in package load order, and every declaration
// it evaluated, indexed by the identity it gave that declaration.
type inventory struct {
	// files and findings keep the report's own order, so neither a group nor a
	// coverage refusal depends on the order a map happened to be walked in.
	files    []checkreport.File
	findings []checkreport.Finding
	atKey    map[string]checkreport.Finding
	// atDisplay keys every file by the display text the run prints its section
	// under, so a section resolves to the file the report lists it. The report
	// carries the raw path, and escaping is what the run prints, so the two are
	// the same path and not two names for it.
	atDisplay map[string]checkreport.File
	// atLimitations keys every context file by the wrapped limitations header the
	// renderer prints for it, so a header resolves without scanning the whole list.
	// The raw paths are already unique: the check report's own decoder refuses a
	// file it states twice.
	atLimitations map[string]checkreport.File
}

// indexReport reads the report into the shape the explain output is matched
// against. A display text or a declaration the report states twice is refused
// here, before any explain text is read, because both would leave the match
// ambiguous.
func indexReport(decoded checkreport.Report) (inventory, error) {
	built := inventory{
		files:         decoded.Files,
		findings:      decoded.Findings,
		atKey:         make(map[string]checkreport.Finding, len(decoded.Findings)),
		atDisplay:     make(map[string]checkreport.File, len(decoded.Files)),
		atLimitations: make(map[string]checkreport.File, len(decoded.Files)),
	}
	for _, file := range decoded.Files {
		// Two files whose display text is one text leave the section printed under
		// it belonging to neither, so the report is refused before the run is read.
		display := report.Escape(file.Path)
		if _, twice := built.atDisplay[display]; twice {
			return inventory{}, fmt.Errorf("the check report lists two files whose display path is %q", display)
		}
		built.atDisplay[display] = file
		if file.Selected {
			continue
		}
		header := report.WrapUnder("", display+": "+limitationsLabel)
		if _, twice := built.atLimitations[header]; twice {
			return inventory{}, fmt.Errorf("the check report lists two files whose limitations header is %q", header)
		}
		built.atLimitations[header] = file
	}
	for _, finding := range decoded.Findings {
		key := declarationKey(finding.File, finding.Name, finding.Line)
		if _, twice := built.atKey[key]; twice {
			return inventory{}, fmt.Errorf("the check report evaluates %q at %s line %d twice",
				finding.Name, finding.File, finding.Line)
		}
		built.atKey[key] = finding
	}
	return built, nil
}

// renderBound states one reported bound the way the report renders it, so the
// check report and the explain output can be compared as text.
func renderBound(time checkreport.Time) string {
	if time.Kind == "unknown" && time.Growth == "unknown" && time.Certainty == "unknown" {
		return "unknown"
	}
	relation := "Θ"
	if time.Kind == "o" {
		relation = "O"
	}
	rendered := relation + "(" + time.Expression + ")"
	if time.Certainty == "conditional" {
		rendered += conditionalSuffix
	}
	return rendered
}
