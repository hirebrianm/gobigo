// Command measure reconciles the measurement evidence of two revisions of
// GoBigO and states the difference as one Markdown report.
//
// Its default mode runs nothing, builds nothing and reads no source. It reads
// only the capture directory the driver made from two completed runs, validates
// that evidence against the v1 report contract and against the explain output
// the same run produced, and derives every figure from it. Nothing is printed
// until every check succeeds: a partial table would state figures whose evidence
// was never verified.
//
// The "fingerprint" mode is the helper the driver invokes around the runs: it
// states one corpus group's actual input sources as a single SHA-256 over the
// files the runs could read, so a capture names the bytes it measured. It reads
// the sources and nothing else, prints the digest alone, and is not part of the
// report's public surface.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/hirebrianm/gobigo/internal/checkreport"
)

// corpusGroups are the three pinned corpora, in the order the measurement
// baseline of docs/concept.md lists them.
var corpusGroups = []string{"group1", "group2", "group3"}

// groupLabels names each corpus the way the measurement baseline names it.
var groupLabels = map[string]string{
	"group1": "GoBigO itself",
	"group2": "Selected GOROOT/src directories",
	"group3": "Selected module roots",
}

// baselineReference is the section of the documentation that records the corpus
// directories, the pinned toolchain and the platform the baseline was measured on.
const baselineReference = "docs/concept.md#measurement-baseline"

// outcomeExits are the statuses a completed check reports for each outcome. An
// operational failure has no report at all, so a status outside this set means
// the evidence is not a measurement.
var outcomeExits = map[string]int{
	"pass":              0,
	"needs_improvement": 2,
	"inconclusive":      3,
}

func main() {
	args := os.Args[1:]
	var err error
	if len(args) > 0 && args[0] == "fingerprint" {
		err = fingerprintRun(args[1:], os.Stdout)
	} else {
		err = run(args, os.Stdout)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "measure: "+err.Error())
		os.Exit(1)
	}
}

// settings are the inputs a capture directory cannot describe about itself: the
// two revisions it was made from, the corpus both sides analyzed and the
// toolchain and platform that ran them. The toolchain's own paths are not among
// them: they are this machine's private directories, no figure depends on them,
// and a report is read somewhere else.
type settings struct {
	capture   string
	base      string
	candidate string
	corpus    string
	goVersion string
	platform  string
}

// toolStateFile is the capture file that states the measurement tool's own
// provenance, beside the input digests it describes.
const toolStateFile = "provenance"

// toolState is the measurement tool's own provenance: the commit this checkout
// was at, the condition Git reports for the tool's own sources over it, and the
// Git blob IDs of the driver script and of the reconciler that ran. The
// analyzers are built from the archived revisions this report names, and the
// reconciler is built from the working tree.
type toolState struct {
	head       string
	state      string
	scriptBlob string
	toolBlob   string
}

// toolScope is the scope the tool's own condition is read over. It is the tool's
// own sources and the modules it builds against, not the archived revisions the
// two analyzers come from.
const toolScope = "tools/measure, internal, go.mod and go.sum"

// toolStateFigures are the four figures the capture's provenance states, in the
// order the driver writes them.
var toolStateFigures = []string{"head", "state", "script", "reconciler"}

// loadToolState reads the capture's provenance and refuses anything that is not
// the four figures in that order. A capture whose tool is unnamed says nothing
// about which bytes reconciled its evidence, so the reconciliation is refused
// rather than stated over an unknown tool.
func loadToolState(path string) (toolState, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- the capture tree is this tool's own input directory.
	if err != nil {
		return toolState{}, fmt.Errorf("cannot read the tool state: %w", err)
	}
	lines := strings.Split(string(data), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) != len(toolStateFigures) {
		return toolState{}, fmt.Errorf("%s states %d line(s), want %d", path, len(lines), len(toolStateFigures))
	}
	values := make([]string, len(lines))
	for position, line := range lines {
		figure, value, ok := strings.Cut(line, "\t")
		if !ok || value == "" || figure != toolStateFigures[position] {
			return toolState{}, fmt.Errorf("%s line %d does not state the %s figure and its value",
				path, position+1, toolStateFigures[position])
		}
		values[position] = value
	}
	state := toolState{head: values[0], state: values[1], scriptBlob: values[2], toolBlob: values[3]}
	// The commit, the script and the reconciler are each named by the Git object
	// ID that holds them.
	for _, figure := range [][2]string{
		{"head", state.head}, {"script", state.scriptBlob}, {"reconciler", state.toolBlob},
	} {
		if !isHash(figure[1]) {
			return toolState{}, fmt.Errorf("%s is %q, which is not a full Git object ID", figure[0], figure[1])
		}
	}
	if state.state != "clean" && state.state != "dirty" {
		return toolState{}, fmt.Errorf("the tool state is %q, which is neither clean nor dirty", state.state)
	}
	return state, nil
}

// evidence is one revision's validated evidence for one corpus group.
type evidence struct {
	checkExit   int
	explainExit int
	// check and explain are the captured streams, kept so the report can state
	// whether the two revisions produced the same output.
	check   stream
	explain stream
	report  checkreport.Report
	// parsed is the explain output read against the check report.
	parsed explainRun
}

// stream is one command's captured output.
type stream struct {
	Stdout string
	Stderr string
}

func run(args []string, stdout io.Writer) error {
	settings, err := parse(args)
	if err != nil {
		return err
	}
	base, err := load(settings.capture, settings.base)
	if err != nil {
		return fmt.Errorf("base %s: %w", settings.base, err)
	}
	candidate, err := load(settings.capture, settings.candidate)
	if err != nil {
		return fmt.Errorf("candidate %s: %w", settings.candidate, err)
	}
	if err := sameCorpus(base, candidate); err != nil {
		return err
	}
	fingerprints, err := loadFingerprints(settings.capture)
	if err != nil {
		return err
	}
	tool, err := loadToolState(filepath.Join(settings.capture, toolStateFile))
	if err != nil {
		return err
	}
	text, err := render(document{settings: settings, base: base, candidate: candidate,
		fingerprints: fingerprints, tool: tool})
	if err != nil {
		return err
	}
	if _, err := io.WriteString(stdout, text); err != nil {
		return fmt.Errorf("cannot write the report: %w", err)
	}
	return nil
}

// parse reads the positional arguments. The capture directory is keyed by full
// commit hashes, so a capture can never carry a label its revision lacks.
func parse(args []string) (settings, error) {
	const want = 6
	if len(args) != want {
		return settings{}, fmt.Errorf("measure takes a capture directory, two revisions, the corpus pin "+
			"and the toolchain and platform: %d argument(s), want %d", len(args), want)
	}
	pinned := settings{
		capture: args[0], base: args[1], candidate: args[2], corpus: args[3],
		goVersion: args[4], platform: args[5],
	}
	for name, hash := range map[string]string{
		"BASE": pinned.base, "CANDIDATE": pinned.candidate, "corpus": pinned.corpus,
	} {
		if !isHash(hash) {
			return settings{}, fmt.Errorf("%s is %q, which is not a full commit hash", name, hash)
		}
	}
	if pinned.base == pinned.candidate {
		return settings{}, fmt.Errorf("both revisions are %s, so nothing is being compared", pinned.base)
	}
	if !filepath.IsAbs(pinned.capture) {
		return settings{}, fmt.Errorf("the capture directory must be absolute, got %q", pinned.capture)
	}
	for _, value := range []string{pinned.goVersion, pinned.platform} {
		if value == "" {
			return settings{}, errors.New("the toolchain and platform must all be stated")
		}
	}
	return pinned, nil
}

// sameCorpus refuses a reconciliation of two revisions that did not measure the
// same files. The declaration keys alone can agree while the file lists do not:
// a file one run selected and the other treated as context carries a different
// set of declarations, so the paths and their selection are compared too, in the
// order the reports state them.
func sameCorpus(base, candidate []evidence) error {
	for index, group := range corpusGroups {
		was, now := base[index].report.Files, candidate[index].report.Files
		if len(was) != len(now) {
			return fmt.Errorf("%s: the two revisions list %d and %d file(s), so they did not measure the same input",
				group, len(was), len(now))
		}
		for position := range was {
			if was[position].Path == now[position].Path && was[position].Selected == now[position].Selected {
				continue
			}
			return fmt.Errorf("%s: file %d is %q selected=%t in one revision and %q selected=%t in the other, "+
				"so the two did not measure the same input",
				group, position, was[position].Path, was[position].Selected,
				now[position].Path, now[position].Selected)
		}
	}
	return nil
}

// isHash reports whether text is a full commit hash: 40 hexadecimal digits for
// SHA-1 and 64 for SHA-256, and nothing else.
func isHash(text string) bool {
	return (len(text) == 40 || len(text) == 64) && isHex(text)
}

// isHex reports whether text holds lowercase hexadecimal digits only.
func isHex(text string) bool {
	for _, digit := range text {
		if (digit < '0' || digit > '9') && (digit < 'a' || digit > 'f') {
			return false
		}
	}
	return true
}

// load reads and validates one revision's whole capture. Every group is read
// before anything is returned, so a revision is either fully evidenced or not
// used at all.
func load(root, hash string) ([]evidence, error) {
	found := make([]evidence, 0, len(corpusGroups))
	for _, group := range corpusGroups {
		dir := filepath.Join(root, hash, group)
		checkExit, err := readExit(filepath.Join(dir, "check.exit"))
		if err != nil {
			return nil, err
		}
		explainExit, err := readExit(filepath.Join(dir, "explain.exit"))
		if err != nil {
			return nil, err
		}
		checkStdout, err := readStream(filepath.Join(dir, "check.stdout"))
		if err != nil {
			return nil, err
		}
		checkStderr, err := readStream(filepath.Join(dir, "check.stderr"))
		if err != nil {
			return nil, err
		}
		report, err := checkreport.Decode(checkStdout)
		if err != nil {
			return nil, fmt.Errorf("cannot read the check report: %w", err)
		}
		if err := validate(group, checkExit, explainExit, report); err != nil {
			return nil, err
		}
		explainStdout, err := readStream(filepath.Join(dir, "explain.stdout"))
		if err != nil {
			return nil, err
		}
		explainStderr, err := readStream(filepath.Join(dir, "explain.stderr"))
		if err != nil {
			return nil, err
		}
		// The decoded report above is the only source of identity, so the explain
		// output is read against it here and nothing is compared afterwards.
		parsed, err := parseExplain(explainStdout, report)
		if err != nil {
			return nil, err
		}
		if len(parsed.stmts) == 0 {
			// A pinned group is measured statement by statement as well as
			// declaration by declaration, so a run that states no statement at all
			// measured less than the group holds and its figures are not the
			// group's.
			return nil, fmt.Errorf("%s: the explain run reports no statement, so it measured no statement of the group",
				group)
		}
		found = append(found, evidence{
			checkExit: checkExit, explainExit: explainExit,
			check:   stream{Stdout: string(checkStdout), Stderr: string(checkStderr)},
			explain: stream{Stdout: string(explainStdout), Stderr: string(explainStderr)},
			report:  report, parsed: parsed,
		})
	}
	return found, nil
}

// readStream reads one captured stream.
func readStream(path string) ([]byte, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- the capture tree is this tool's own input directory.
	if err != nil {
		return nil, fmt.Errorf("cannot read a captured stream: %w", err)
	}
	return data, nil
}

// readExit reads one captured exit status.
func readExit(path string) (int, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- the capture tree is this tool's own input directory.
	if err != nil {
		return 0, fmt.Errorf("cannot read an exit status: %w", err)
	}
	text := strings.TrimSpace(string(data))
	status, err := strconv.Atoi(text)
	if err != nil || status < 0 {
		return 0, fmt.Errorf("%q is not an exit status", text)
	}
	return status, nil
}

// validate holds one side's evidence to the contract the measurement is made
// against: a package-mode constant-budget check that excluded nothing, whose
// exit status is the one its outcome reports, and an explain that completed.
func validate(group string, checkExit, explainExit int, report checkreport.Report) error {
	if report.Mode != "package" {
		return fmt.Errorf("%s: the check ran in %q mode, not package", group, report.Mode)
	}
	if report.Budget != "constant" {
		return fmt.Errorf("%s: the check applied the %q budget, not constant", group, report.Budget)
	}
	if len(report.Skipped) != 0 || len(report.Partial) != 0 {
		return fmt.Errorf("%s: the check excluded %d declaration(s) and partially assessed %d, so it "+
			"certified fewer declarations than the corpus holds", group, len(report.Skipped), len(report.Partial))
	}
	if report.Counts.Evaluated == 0 {
		return fmt.Errorf("%s: the check evaluated no declaration, so it measured nothing", group)
	}
	want, ok := outcomeExits[report.Outcome]
	if !ok {
		return fmt.Errorf("%s: the check outcome %q is not one a completed run reports", group, report.Outcome)
	}
	if checkExit != want {
		return fmt.Errorf("%s: the check exited %d, which is not the %d its %q outcome reports",
			group, checkExit, want, report.Outcome)
	}
	if explainExit != 0 {
		return fmt.Errorf("%s: explain exited %d, so it did not complete", group, explainExit)
	}
	return nil
}
