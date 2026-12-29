package main

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/hirebrianm/gobigo/internal/checkreport"
)

// The explain run prints a model note, one "Package files in" header per
// directory, one section per selected file, and then the results of each
// section. Indentation is what gives a row its meaning, so every rule here
// counts leading spaces exactly and says nothing about text it cannot place.

const (
	// notePrefix introduces the model note, whose continuation lines are indented.
	notePrefix = "Note:"
	// groupPrefix introduces the list of every file one directory loaded.
	groupPrefix = "Package files in "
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
// the storage measures reported under it.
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
	// sections are the selected files the run reported a section for, in order.
	sections []string
	// decls and stmts are keyed by identity, so a duplicate cannot hide.
	decls map[string]record
	stmts map[string]record
}

// parseExplain splits one explain run into its column-zero lines and its
// indented result rows, and places every row under the file it was reported
// under. Nothing is inferred: a row that cannot be placed, a repeated section, a
// header the check run does not list, or a bound no result renders is an error,
// and the whole run is refused.
func parseExplain(stdout []byte, files []checkreport.File) (explainRun, error) {
	listed := make(map[string]bool, len(files))
	selected := map[string]bool{}
	context := map[string]bool{}
	for _, file := range files {
		listed[file.Path] = true
		if file.Selected {
			selected[file.Path] = true
		} else {
			context[file.Path] = true
		}
	}
	parse := parser{
		run:       explainRun{decls: map[string]record{}, stmts: map[string]record{}},
		listed:    listed,
		selected:  selected,
		context:   context,
		sectioned: map[string]bool{},
		// The run opens with its note, before any file, so the lines under it are
		// prose until a section says otherwise.
		inHeader: true,
	}
	lines := splitLines(stdout)
	for index := 0; index < len(lines); index++ {
		line := lines[index]
		if line == "" {
			continue
		}
		if leading(line) > 0 {
			if parse.inHeader {
				// A measured row means something only inside the section of the file
				// it was reported under, so one outside any section is a row whose
				// evidence is nobody's.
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
	if missing := parse.unsectioned(); len(missing) > 0 {
		return explainRun{}, fmt.Errorf("the run reports no section for %d selected file(s), the first %q",
			len(missing), missing[0])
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

// parser holds the state of one explain run while it is read.
type parser struct {
	run       explainRun
	listed    map[string]bool
	selected  map[string]bool
	context   map[string]bool
	sectioned map[string]bool
	// file is the selected file the indented rows belong to, empty outside a
	// section.
	file string
	// owner is the declaration a storage row belongs to.
	owner string
	// inHeader holds while the run is inside a note, a directory header or a
	// context header, whose indented lines are prose and not results.
	inHeader bool
}

// readHeader reads one column-zero line, which opens a section, states a
// directory's file list, states a context file's limitations, or is none of
// those and ends the run.
func (parse *parser) readHeader(line string, lines []string, index *int) error {
	parse.inHeader = true
	parse.file = ""
	parse.owner = ""
	switch {
	case strings.HasPrefix(line, notePrefix):
		return nil
	case strings.HasPrefix(line, groupPrefix):
		// A directory header wraps under the column margin, and the file list that
		// follows it is indented, so the header runs to the last column-zero line
		// before that list.
		for *index+1 < len(lines) && lines[*index+1] != "" && leading(lines[*index+1]) == 0 {
			*index++
		}
		return nil
	}
	if parse.listed[line] {
		if parse.sectioned[line] {
			return fmt.Errorf("the run reports more than one section for %q", line)
		}
		if parse.context[line] {
			return fmt.Errorf("the run reports a section for %q, which the check run lists as context only", line)
		}
		parse.sectioned[line] = true
		parse.run.sections = append(parse.run.sections, line)
		parse.file = line
		parse.inHeader = false
		return nil
	}
	path, ok := parse.contextHeader(line, lines, index)
	if !ok {
		return fmt.Errorf("the run reports %q, which is neither a listed file nor a limitations header", line)
	}
	if !parse.listed[path] {
		return fmt.Errorf("the run states limitations for %q, which the check run does not list", path)
	}
	return nil
}

// contextHeader reads a context file's header and advances the index past the
// lines it wrapped onto. A header wraps at the column margin without breaking a
// word, so the path and its label can arrive apart in any of several pieces; the
// label always ends the block, which is what identifies the pieces without
// guessing where the wrap fell.
func (parse *parser) contextHeader(line string, lines []string, index *int) (string, bool) {
	text := line
	for start := *index; !strings.HasSuffix(text, limitationsLabel); {
		if *index-start >= 4 || *index+1 >= len(lines) || lines[*index+1] == "" || leading(lines[*index+1]) != 0 {
			return "", false
		}
		*index++
		text += " " + lines[*index]
	}
	text = strings.TrimSuffix(strings.TrimSpace(strings.TrimSuffix(text, limitationsLabel)), ":")
	return text, true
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

// declaration reads one function or method result.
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
	if _, twice := parse.run.decls[key]; twice {
		return fmt.Errorf("the declaration %q at %s line %d is reported twice", found[1], file, number)
	}
	parse.run.decls[key] = record{
		Identity: fmt.Sprintf("%s:%d %s", file, number, found[1]),
		Bound:    found[3],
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

// unsectioned names the selected files the run reported no section for, in a
// stable order.
func (parse *parser) unsectioned() []string {
	missing := make([]string, 0, len(parse.selected))
	for path := range parse.selected {
		if !parse.sectioned[path] {
			missing = append(missing, path)
		}
	}
	slices.Sort(missing)
	return missing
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

// crossCheck holds one side's explain output to the check report it came from.
// The two describe the same run, so every declaration the check evaluated must
// have a section, a header and a bound, and every bound they share must agree.
func crossCheck(report checkreport.Report, run explainRun) error {
	sectioned := make(map[string]bool, len(run.sections))
	for _, path := range run.sections {
		sectioned[path] = true
	}
	for _, file := range report.Files {
		if file.Selected && !sectioned[file.Path] {
			return fmt.Errorf("%s has a check report but no explain section", file.Path)
		}
	}
	seen := map[string]bool{}
	for _, finding := range report.Findings {
		key := declarationKey(finding.File, finding.Name, finding.Line)
		if seen[key] {
			return fmt.Errorf("the check report evaluates %q at %s line %d twice", finding.Name, finding.File, finding.Line)
		}
		seen[key] = true
		measured, ok := run.decls[key]
		if !ok {
			return fmt.Errorf("the check report evaluates %q at %s line %d, which explain reports no header for",
				finding.Name, finding.File, finding.Line)
		}
		measured.Verdict = finding.Verdict
		measured.Time = finding.Time
		run.decls[key] = measured
		if caseHeadings[measured.Bound] {
			// A search names its two cases and states no single bound, so the report's
			// own time must state the same thing in its own words. A supported time
			// beside a case heading would be two answers to one question, and one of
			// them would be wrong.
			if want := renderBound(finding.Time); want != "unknown" {
				return fmt.Errorf("%q at %s line %d is bound %s in the check report and a case heading in explain",
					finding.Name, finding.File, finding.Line, want)
			}
			continue
		}
		if want := renderBound(finding.Time); want != measured.Bound {
			return fmt.Errorf("%q at %s line %d is bound %s in the check report and %s in explain",
				finding.Name, finding.File, finding.Line, want, measured.Bound)
		}
	}
	for key := range run.decls {
		if !seen[key] {
			return fmt.Errorf("explain reports %q, which the check report does not evaluate", run.decls[key].Identity)
		}
	}
	return nil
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
