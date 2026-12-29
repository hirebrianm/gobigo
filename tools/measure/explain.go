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
			// A measured row means something only inside the section of the file it
			// was reported under, so one outside any section is a row whose evidence
			// is nobody's. The run opens with its note, before any file, so the
			// lines under a note, a directory header or a limitations header are
			// prose until a section says otherwise.
			if parse.file == "" {
				if measured(line) {
					return explainRun{}, fmt.Errorf("the measured row %q sits outside every selected section",
						strings.TrimSpace(line))
				}
				continue
			}
			if err := parse.readRow(parse.file, line); err != nil {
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
	if err := pairSpace(parse.run); err != nil {
		return explainRun{}, err
	}
	return parse.run, nil
}

// solitaryMeasures are the storage measures one proof states at most one of. The
// recursion proofs state a stack measure where the sum proofs state a total, and
// the clone and buffer proofs state a cumulative allocation, so two of them under
// one declaration is a shape no proof renders.
var solitaryMeasures = []string{"total space", "stack space", "cumulative allocation"}

// pairSpace holds the storage rows to the pairing the analysis validates: a
// declaration's additional and output space are reported together or not at all,
// so one alone means a row was lost, and a solitary or doubled measure among the
// three that exclude one another means a row was invented.
func pairSpace(run explainRun) error {
	for _, key := range sortedStrings(run.decls) {
		declaration := run.decls[key]
		space := declaration.Space
		_, additional := space["additional space"]
		_, output := space["output space"]
		if additional != output {
			return fmt.Errorf("%s states additional space without output space, or the reverse", declaration.Identity)
		}
		stated := make([]string, 0, len(solitaryMeasures))
		for _, measure := range solitaryMeasures {
			if _, ok := space[measure]; ok {
				stated = append(stated, measure)
			}
		}
		switch {
		case len(stated) > 1:
			return fmt.Errorf("%s states %s together, which no proof states", declaration.Identity,
				strings.Join(stated, " and "))
		case len(stated) == 1 && !additional:
			return fmt.Errorf("%s states %s with no additional or output space", declaration.Identity, stated[0])
		}
	}
	return nil
}

// sortedStrings returns a slice's values in a stable order, so a refusal never
// depends on the order a map happened to be walked in.
func sortedStrings(values map[string]record) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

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
}

// readHeader reads one column-zero line, which opens a section, states one
// directory's file list, states a context file's limitations, or is none of
// those and ends the run.
func (parse *parser) readHeader(line string, lines []string, index *int) error {
	parse.file = ""
	parse.owner = ""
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

// readRow places one indented result row under its file.
func (parse *parser) readRow(file, line string) error {
	if found := declarationHeader.FindStringSubmatch(line); found != nil {
		return parse.declaration(file, found)
	}
	if found := statementHeader.FindStringSubmatch(line); found != nil {
		return parse.statement(file, found)
	}
	if found := spaceHeader.FindStringSubmatch(line); found != nil {
		return parse.space(file, found)
	}
	if isMalformed(line) {
		return fmt.Errorf("the measured header under %s is malformed: %q", file, strings.TrimSpace(line))
	}
	return nil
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
	if !validBound(found[3]) {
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
		if want != "unknown" {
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
	return nil
}

// statement reads one statement result.
func (parse *parser) statement(file string, found []string) error {
	line, lineErr := strconv.Atoi(found[1])
	column, columnErr := strconv.Atoi(found[2])
	if lineErr != nil || columnErr != nil || line <= 0 || column <= 0 {
		return fmt.Errorf("the statement under %s states no position", file)
	}
	if !validBound(found[3]) {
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

// space reads one storage measure row and keeps its value under the declaration
// it was reported beneath.
func (parse *parser) space(file string, found []string) error {
	if parse.owner == "" {
		return fmt.Errorf("the %s row under %s has no declaration above it", found[1], file)
	}
	value, perInvocation := strings.CutSuffix(found[2], invocationSuffix)
	if !perInvocation {
		// The suffix is what says the figure is one invocation's, so a row without
		// it states a figure over no stated scope.
		return fmt.Errorf("the %s row under %s states %q, which no measure states per invocation",
			found[1], file, found[2])
	}
	if !validBound(value) {
		return fmt.Errorf("the %s row under %s states the bound %q, which no measure renders",
			found[1], file, value)
	}
	if class := classOf(value); class != classEstablished && class != classConditional {
		// A storage proof states a bound it proved, so an unknown or a pair of cases
		// here would be a measure the analysis never supported.
		return fmt.Errorf("the %s row under %s states %q, and no supported storage measure states that",
			found[1], file, value)
	}
	declaration := parse.run.decls[parse.owner]
	if _, twice := declaration.Space[found[1]]; twice {
		return fmt.Errorf("the %s row of %s is reported twice", found[1], declaration.Identity)
	}
	declaration.Space[found[1]] = value
	parse.run.decls[parse.owner] = declaration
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
		trimmed := strings.TrimPrefix(line, "    ")
		if strings.HasPrefix(trimmed, "statement, line ") {
			return true
		}
		for _, measure := range spaceMeasures {
			if strings.HasPrefix(trimmed, measure+":") {
				return true
			}
		}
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
		!spaceHeader.MatchString(line)
}

// validBound reports whether text is a bound a result renders: the relation the
// analysis states over its expression, optionally marked conditional, or the two
// case headings a search states instead of one bound.
func validBound(text string) bool {
	if text == "unknown" || caseHeadings[text] {
		return true
	}
	expression := strings.TrimSuffix(text, " (conditional)")
	if !strings.HasPrefix(expression, "Θ(") && !strings.HasPrefix(expression, "O(") {
		return false
	}
	if !strings.HasSuffix(expression, ")") {
		return false
	}
	// An empty relation states a bound over nothing, so it is not a bound at all.
	// The relation is a multi-byte rune, so the expression is cut at the parenthesis
	// rather than at a fixed offset.
	inner := expression[strings.Index(expression, "(")+1 : len(expression)-1]
	return strings.TrimSpace(inner) != ""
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
		rendered += " (conditional)"
	}
	return rendered
}
