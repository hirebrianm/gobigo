package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/checkreport"
	"github.com/hirebrianm/gobigo/internal/complexityqa"
)

const (
	baseHash      = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	candidateHash = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	corpusHash    = "cccccccccccccccccccccccccccccccccccccccc"
	headHash      = "dddddddddddddddddddddddddddddddddddddddd"
	scriptBlob    = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	toolBlob      = "ffffffffffffffffffffffffffffffffffffffff"
)

func constantBound() analysis.Bound {
	return analysis.Bound{
		Kind:       analysis.Theta,
		Expression: "1",
		Growth:     analysis.GrowthConstant,
		Certainty:  analysis.CertaintyEstablished,
		Evidence:   []string{"every statement in the body is a supported constant-time operation"},
	}
}

// conditionalBound states the same constant bound as constantBound, resting it on
// the assumption a caller supplies.
func conditionalBound(assumption string) analysis.Bound {
	return analysis.Bound{
		Kind:        analysis.Theta,
		Expression:  "1",
		Growth:      analysis.GrowthConstant,
		Certainty:   analysis.CertaintyConditional,
		Assumptions: []string{assumption},
		Evidence:    []string{"every statement in the body is a supported constant-time operation"},
	}
}

func linearBound() analysis.Bound {
	return analysis.Bound{
		Kind:       analysis.Theta,
		Expression: "1 + n",
		Growth:     analysis.GrowthLinear,
		Dimension: analysis.Dimension{
			Name: "values", Symbol: "n", Definition: "n = len(values)",
		},
		Certainty: analysis.CertaintyEstablished,
		Evidence:  []string{"the body holds exactly one range loop and the rules proved it linear"},
	}
}

// known and unknown are the two declarations the fixture report evaluates: one
// the analysis proved constant, one it proved nothing about.
func known() complexityqa.Declaration {
	return complexityqa.Declaration{File: fileA, Name: "func Known", Line: 3, Bound: constantBound()}
}

func unknown() complexityqa.Declaration {
	return complexityqa.Declaration{File: fileA, Name: "func Unknown", Line: 8}
}

// reportJSON builds one v1 report the way the check command does, so the decoder
// verifies it against real aggregation rather than against a hand-written count.
func reportJSON(t *testing.T, declarations []complexityqa.Declaration, files []checkreport.File) string {
	t.Helper()
	return marshal(t, checkreport.New(summarize(declarations), true, files))
}

func summarize(declarations []complexityqa.Declaration) complexityqa.Summary {
	budget := complexityqa.Budget{Kind: complexityqa.BudgetConstantTime}
	return complexityqa.Aggregate(budget, complexityqa.Budgeted(budget, declarations), 0, 0)
}

func marshal(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(data)
}

func fixtureFiles() []checkreport.File {
	return []checkreport.File{
		{Path: fileA, Selected: true},
		{Path: fileB, Selected: false, Imports: 1},
	}
}

// writeCapture lays one revision's evidence out for every group, so a test can
// mutate one stream and leave the rest of the capture intact. The input
// fingerprints are run-level, not per revision: one capture states one digest
// per group no matter how many revisions it holds.
func writeCapture(t *testing.T, root string, hashes []string, check, explain string, checkExit, explainExit string) {
	t.Helper()
	for _, hash := range hashes {
		for _, group := range corpusGroups {
			dir := filepath.Join(root, hash, group)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
			for name, text := range map[string]string{
				"check.stdout":   check,
				"check.stderr":   "",
				"check.exit":     checkExit,
				"explain.stdout": explain,
				"explain.stderr": "",
				"explain.exit":   explainExit,
			} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
					t.Fatalf("write %s: %v", name, err)
				}
			}
		}
	}
	for _, group := range corpusGroups {
		if err := os.WriteFile(filepath.Join(root, group+".sha256"), []byte(fixtureDigest(group)+"\n"), 0o600); err != nil {
			t.Fatalf("write %s.sha256: %v", group, err)
		}
	}
	writeToolState(t, root, fixtureToolState())
}

// fixtureToolState states the capture's tool provenance the way the driver
// states a clean run's: the four figures in the order the driver writes them.
func fixtureToolState() string {
	return "head\t" + headHash + "\nstate\tclean\nscript\t" + scriptBlob +
		"\nreconciler\t" + toolBlob + "\n"
}

// writeToolState states the capture's tool provenance, so a test can state a
// dirty run's without building a whole capture around it.
func writeToolState(t *testing.T, root, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, toolStateFile), []byte(text), 0o600); err != nil {
		t.Fatalf("write %s: %v", toolStateFile, err)
	}
}

// fixtureDigest states a synthetic capture fingerprint the way the driver
// states a real one: a lowercase SHA-256 hex digest keyed by the group it
// names, so two groups never share a fixture digest.
func fixtureDigest(group string) string {
	sum := sha256.Sum256([]byte("fixture " + group))
	return hex.EncodeToString(sum[:])
}

func captureRoot(t *testing.T) string {
	t.Helper()
	return t.TempDir()
}

func TestLoadReadsValidEvidence(t *testing.T) {
	root := captureRoot(t)
	check := reportJSON(t, []complexityqa.Declaration{known(), unknown()}, fixtureFiles())
	writeCapture(t, root, []string{baseHash, candidateHash}, check, realisticExplain, "3", "0")
	base, err := load(root, baseHash)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(base) != len(corpusGroups) {
		t.Fatalf("loaded %d groups, want %d", len(base), len(corpusGroups))
	}
	if got := base[0].report.Counts; got.Evaluated != 2 || got.Established != 1 || got.Unknown != 1 {
		t.Errorf("counts = %+v", got)
	}
	if got := base[0].report.Outcome; got != "inconclusive" {
		t.Errorf("outcome = %q, want inconclusive", got)
	}
	if len(base[0].parsed.decls) != 2 {
		t.Errorf("declarations = %d, want 2", len(base[0].parsed.decls))
	}
}

func TestLoadReadsASupportedBoundTheBudgetRejects(t *testing.T) {
	// A proved linear bound is supported and over a constant budget at once, so
	// this is the evidence of a run that decides needs_improvement and exits 2.
	// The bound renders with the expression it states, and the report and the
	// explain output of the same run must agree on that text.
	root := captureRoot(t)
	linear := complexityqa.Declaration{File: fileA, Name: "func Known", Line: 3, Bound: linearBound()}
	check := reportJSON(t, []complexityqa.Declaration{linear, unknown()}, fixtureFiles())
	explain := strings.Replace(realisticExplain, "func Known, line 3: Θ(1)", "func Known, line 3: Θ(1 + n)", 1)
	writeCapture(t, root, []string{baseHash}, check, explain, "2", "0")
	side, err := load(root, baseHash)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	report := side[0].report
	if report.Outcome != "needs_improvement" || side[0].checkExit != 2 {
		t.Errorf("outcome = %q with exit %d, want needs_improvement with exit 2", report.Outcome, side[0].checkExit)
	}
	if report.Counts.Established != 1 || report.Counts.Over != 1 {
		t.Errorf("counts = %+v, want one established declaration over the budget", report.Counts)
	}
	found := side[0].parsed.decls[declarationKey(fileA, "func Known", 3)]
	if found.Bound != "Θ(1 + n)" {
		t.Errorf("bound = %q, want Θ(1 + n)", found.Bound)
	}
	if found.Verdict != "over" {
		t.Errorf("verdict = %q, want over", found.Verdict)
	}
}

func TestLoadRefusesEvidenceThatIsNotAMeasurement(t *testing.T) {
	valid := []complexityqa.Declaration{known(), unknown()}
	cases := []struct {
		name         string
		declarations []complexityqa.Declaration
		files        []checkreport.File
		// fileMode and noBudget rebuild the report the way a different run would,
		// so the refusal is tested against a real report and not a broken one.
		fileMode    bool
		noBudget    bool
		explain     string
		checkExit   string
		explainExit string
		missing     string
		want        string
	}{
		{
			name:         "the check exited with a status its outcome does not report",
			declarations: valid, files: fixtureFiles(), explain: realisticExplain,
			checkExit: "0", explainExit: "0",
			want: "which is not the 3 its",
		},
		{
			name:         "explain did not complete",
			declarations: valid, files: fixtureFiles(), explain: realisticExplain,
			checkExit: "3", explainExit: "1",
			want: "did not complete",
		},
		{
			name:         "a capture file is missing",
			declarations: valid, files: fixtureFiles(), explain: realisticExplain,
			checkExit: "3", explainExit: "0", missing: "check.stderr",
			want: "cannot read a captured stream",
		},
		{
			name:         "an exit status is not a number",
			declarations: valid, files: fixtureFiles(), explain: realisticExplain,
			checkExit: "soon", explainExit: "0",
			want: "is not an exit status",
		},
		{
			name:         "explain contradicts the check report",
			declarations: valid, files: fixtureFiles(),
			explain:   strings.Replace(realisticExplain, "func Known, line 3: Θ(1)", "func Known, line 3: Θ(1 + n)", 1),
			checkExit: "3", explainExit: "0",
			want: "in the check report and",
		},
		{
			name:         "explain reports a declaration the check did not evaluate",
			declarations: valid, files: fixtureFiles(),
			explain: strings.Replace(realisticExplain, "        expression, line 9:12: Θ(1)\n",
				"        expression, line 9:12: Θ(1)\n  func Extra, line 20: unknown\n", 1),
			checkExit: "3", explainExit: "0",
			want: "which the check report does not evaluate",
		},
		{
			name:         "the explain run states no statement",
			declarations: valid, files: fixtureFiles(),
			explain: strings.Replace(strings.Replace(realisticExplain,
				"    statement, line 4:2: Θ(1)\n", "", 1),
				"    statement, line 9:2: unknown\n", "", 1),
			checkExit: "3", explainExit: "0",
			want: "reports no statement",
		},
		{
			name:         "a case heading beside a supported time",
			declarations: valid, files: fixtureFiles(),
			explain: strings.Replace(realisticExplain, "func Known, line 3: Θ(1)",
				"func Known, line 3: two established cases", 1),
			checkExit: "3", explainExit: "0",
			want: "a case heading in explain",
		},
		{
			name:         "the check ran in file mode",
			declarations: valid, files: fixtureFiles(), explain: realisticExplain,
			fileMode: true, checkExit: "0", explainExit: "0",
			want: "not package",
		},
		{
			name:         "the check applied no budget",
			declarations: valid, files: fixtureFiles(), explain: realisticExplain,
			noBudget: true, checkExit: "3", explainExit: "0",
			want: "not constant",
		},
		{
			name:         "the check evaluated nothing",
			declarations: nil, files: fixtureFiles(), explain: realisticExplain,
			checkExit: "3", explainExit: "0",
			want: "evaluated no declaration",
		},
		{
			name: "the check excluded a declaration",
			declarations: []complexityqa.Declaration{
				{
					File: fileA, Name: "func Skipped", Line: 12, Bound: constantBound(),
					Skip: complexityqa.Skip{Whole: true, Reason: "a directive excludes it", Line: 11},
				},
			},
			files: fixtureFiles(), explain: realisticExplain,
			checkExit: "3", explainExit: "0",
			want: "excluded 1 declaration(s)",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := captureRoot(t)
			check := reportJSON(t, testCase.declarations, testCase.files)
			if testCase.fileMode {
				selected := make([]checkreport.File, 0, len(testCase.files))
				for _, file := range testCase.files {
					file.Selected = true
					selected = append(selected, file)
				}
				check = marshal(t, checkreport.New(summarize(testCase.declarations), false, selected))
			}
			if testCase.noBudget {
				empty := complexityqa.Aggregate(complexityqa.Budget{},
					complexityqa.Budgeted(complexityqa.Budget{}, testCase.declarations), 0, 0)
				check = marshal(t, checkreport.New(empty, true, testCase.files))
			}
			writeCapture(t, root, []string{baseHash}, check, testCase.explain, testCase.checkExit, testCase.explainExit)
			if testCase.missing != "" {
				if err := os.Remove(filepath.Join(root, baseHash, corpusGroups[0], testCase.missing)); err != nil {
					t.Fatalf("remove: %v", err)
				}
			}
			if _, err := load(root, baseHash); err == nil {
				t.Fatalf("load accepted evidence it should refuse, want a mention of %q", testCase.want)
			} else if !strings.Contains(err.Error(), testCase.want) {
				t.Errorf("load = %v, want a mention of %q", err, testCase.want)
			}
		})
	}
}

func TestParseRefusesAnUnlabelledCapture(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"too few arguments", []string{baseHash}, "want 6"},
		{"an abbreviated revision", []string{"/tmp", "d9c0955", candidateHash, corpusHash, "go1.27.4", "Darwin/arm64"},
			"not a full commit hash"},
		{"the same revision twice", []string{"/tmp", baseHash, baseHash, corpusHash, "go1.27.4", "Darwin/arm64"},
			"nothing is being compared"},
		{"a relative capture directory", []string{"capture", baseHash, candidateHash, corpusHash, "go1.27.4", "Darwin/arm64"},
			"must be absolute"},
		{"no platform", []string{"/tmp", baseHash, candidateHash, corpusHash, "go1.27.4", ""},
			"must all be stated"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := parse(testCase.args); err == nil {
				t.Fatalf("parse accepted %v, want a mention of %q", testCase.args, testCase.want)
			} else if !strings.Contains(err.Error(), testCase.want) {
				t.Errorf("parse = %v, want a mention of %q", err, testCase.want)
			}
		})
	}
}

func TestRenderIsDeterministicAndStatesEveryFigure(t *testing.T) {
	root := captureRoot(t)
	check := reportJSON(t, []complexityqa.Declaration{known(), unknown()}, fixtureFiles())
	writeCapture(t, root, []string{baseHash, candidateHash}, check, realisticExplain, "3", "0")
	doc, err := reconciled(root)
	if err != nil {
		t.Fatalf("reconciled: %v", err)
	}
	first, err := render(doc)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	second, err := render(doc)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if first != second {
		t.Errorf("two renders of one capture differ")
	}
	for _, want := range []string{
		baseHash, candidateHash, corpusHash, "## Measurements", "## Commands",
		// The storage measures are counted apart, so a gained additional row can
		// never stand beside a lost output row in one figure.
		"| group1 | base | 2 | 1 | 0 | 1 | 1 | 2 | 1 | 1 | 1 | 0 | 0 | 0 | 1 | 0 | 1 |",
		"## Newly supported and lost",
		"| declaration bound | newly supported | 0 | 0 | 0 | 0 |",
		"| statement bound | lost | 0 | 0 | 0 | 0 |",
		"| storage row | newly supported | 0 | 0 | 0 | 0 |",
		"## Movements",
		"| none | no movement | 0 | 0 | 0 | 0 |",
		"A population with no row did not move",
		"only a declaration also compares its\nwhole reported time",
		"Statement counts use headers with exactly four leading spaces",
		"including those inside loops or branches at that depth",
		"Bounded includes conditional results",
		"A local bound proves no whole declaration",
		"no digest pins their history",
		"it fixes group1's targets only",
		// The provenance names the bytes each group's runs read, and states
		// group1's archived corpus apart from the current external sources.
		fixtureDigest("group1"),
		fixtureDigest("group2"),
		fixtureDigest("group3"),
		"over the archived corpus",
		"over the current sources",
		"cannot exclude a transient change",
		// The tool's own provenance names the commit the working tree was at, its
		// condition, and the object IDs of the script and reconciler that ran.
		headHash, scriptBlob, toolBlob,
		"clean over tools/measure, internal, go.mod and go.sum",
		"built from the working tree",
		"| all groups | net |",
	} {
		if !strings.Contains(first, want) {
			t.Errorf("the report does not state %q", want)
		}
	}
	for _, unwanted := range []string{"/goroot", "/modcache"} {
		if strings.Contains(first, unwanted) {
			t.Errorf("the report states the private path %q", unwanted)
		}
	}
	if want := len(spaceMeasures) + 10; len(columnHeadings) != want || len(measure(doc.base[0])) != len(columnHeadings) {
		t.Errorf("the measurement columns and the counted figures disagree")
	}
}

func TestRenderStatesMovementBehindEqualTotals(t *testing.T) {
	root := captureRoot(t)
	base := reportJSON(t, []complexityqa.Declaration{known(), unknown()}, fixtureFiles())
	// The candidate proves the second declaration constant, and loses the proof of
	// the first: every total is unchanged, so a report that read totals alone would
	// call this no movement at all.
	candidate := reportJSON(t, []complexityqa.Declaration{
		{File: fileA, Name: "func Known", Line: 3},
		{File: fileA, Name: "func Unknown", Line: 8, Bound: constantBound()},
	}, fixtureFiles())
	candidateExplain := strings.Replace(strings.Replace(realisticExplain,
		"func Known, line 3: Θ(1)", "func Known, line 3: unknown", 1),
		"func Unknown, line 8: unknown", "func Unknown, line 8: Θ(1)", 1)
	writeCapture(t, root, []string{baseHash}, base, realisticExplain, "3", "0")
	writeCapture(t, root, []string{candidateHash}, candidate, candidateExplain, "3", "0")
	doc, err := reconciled(root)
	if err != nil {
		t.Fatalf("reconciled: %v", err)
	}
	text, err := render(doc)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(text, "| group1 | net | "+strings.Repeat("0 | ", 14)+"0 |") {
		t.Errorf("the net row does not read as no change:\n%s", text)
	}
	// Equal totals hide this: one declaration gained a proof and another lost it,
	// so both directions are counted and never netted into no movement, and the
	// gross table states both figures instead of one difference.
	for _, want := range []string{
		"| declaration bound | established to unknown | 1 | 1 | 1 | 3 |",
		"| declaration bound | unknown to established | 1 | 1 | 1 | 3 |",
		"| declaration verdict | inconclusive to within | 1 | 1 | 1 | 3 |",
		"| declaration verdict | within to inconclusive | 1 | 1 | 1 | 3 |",
		"| declaration bound | newly supported | 1 | 1 | 1 | 3 |",
		"| declaration bound | lost | 1 | 1 | 1 | 3 |",
		"Gains and losses are never netted",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the report does not state %q:\n%s", want, text)
		}
	}
}

// TestRenderCountsStorageTransitionsPerMeasure holds the storage rows to the
// measure they belong to. The candidate changes one measure of one declaration
// and leaves every figure of the measurement table untouched, so a report that
// counted storage as one figure would state no movement at all.
func TestRenderCountsStorageTransitionsPerMeasure(t *testing.T) {
	root := captureRoot(t)
	check := reportJSON(t, []complexityqa.Declaration{known(), unknown()}, fixtureFiles())
	writeCapture(t, root, []string{baseHash}, check, realisticExplain, "3", "0")
	candidateExplain := strings.Replace(realisticExplain,
		"additional space: Θ(1) per invocation", "additional space: Θ(1 + n) (conditional) per invocation", 1)
	writeCapture(t, root, []string{candidateHash}, check, candidateExplain, "3", "0")
	doc, err := reconciled(root)
	if err != nil {
		t.Fatalf("reconciled: %v", err)
	}
	text, err := render(doc)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(text, "| storage additional space | established to conditional | 1 | 1 | 1 | 3 |") {
		t.Errorf("the report does not count the changed additional space row:\n%s", text)
	}
	if strings.Contains(text, "storage output space") {
		t.Errorf("the report counts an output space row that did not move:\n%s", text)
	}
	if !strings.Contains(text, "| group1 | candidate | 2 | 1 | 0 | 1 | 1 | 2 | 1 | 1 | 1 | 0 | 0 | 0 | 1 | 0 | 1 |") {
		t.Errorf("the candidate's own storage figures are unchanged:\n%s", text)
	}
}

// TestRenderStatesSimultaneousSwaps holds a report to the gross figures of two
// swaps that leave every measurement figure and every net figure at zero: the two
// statement bounds exchange, and one storage pair moves to the other declaration.
func TestRenderStatesSimultaneousSwaps(t *testing.T) {
	root := captureRoot(t)
	check := reportJSON(t, []complexityqa.Declaration{known(), unknown()}, fixtureFiles())
	candidateExplain := strings.Replace(realisticExplain,
		"  func Known, line 3: Θ(1)\n"+
			"    the body performs only supported constant-time operations\n"+
			"    additional space: Θ(1) per invocation\n"+
			"    output space: Θ(1) per invocation\n"+
			"    space evidence:\n"+
			"        a fixed logical call frame\n"+
			"    statement, line 4:2: Θ(1)\n"+
			"      return of supported scalar values\n"+
			"  func Unknown, line 8: unknown\n"+
			"    Unknown is not a supported constant-time function\n"+
			"    statement, line 9:2: unknown\n",
		"  func Known, line 3: Θ(1)\n"+
			"    the body performs only supported constant-time operations\n"+
			"    statement, line 4:2: unknown\n"+
			"  func Unknown, line 8: unknown\n"+
			"    Unknown is not a supported constant-time function\n"+
			"    additional space: Θ(1) per invocation\n"+
			"    output space: Θ(1) per invocation\n"+
			"    space evidence:\n"+
			"        a fixed logical call frame\n"+
			"    statement, line 9:2: Θ(1)\n", 1)
	if candidateExplain == realisticExplain {
		t.Fatal("the fixture did not swap the statement bound or the storage pair")
	}
	writeCapture(t, root, []string{baseHash}, check, realisticExplain, "3", "0")
	writeCapture(t, root, []string{candidateHash}, check, candidateExplain, "3", "0")
	doc, err := reconciled(root)
	if err != nil {
		t.Fatalf("reconciled: %v", err)
	}
	text, err := render(doc)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(text, "| group1 | net | "+strings.Repeat("0 | ", 14)+"0 |") {
		t.Errorf("every figure of the measurement table stands still:\n%s", text)
	}
	// Each swapped record states a gain beside a loss of the same size, and the
	// storage rows state two of each because the pair moves as a pair.
	for _, want := range []string{
		"| statement bound | established to unknown | 1 | 1 | 1 | 3 |",
		"| statement bound | unknown to established | 1 | 1 | 1 | 3 |",
		"| statement bound | newly supported | 1 | 1 | 1 | 3 |",
		"| statement bound | lost | 1 | 1 | 1 | 3 |",
		"| storage additional space | gained | 1 | 1 | 1 | 3 |",
		"| storage additional space | lost | 1 | 1 | 1 | 3 |",
		"| storage output space | gained | 1 | 1 | 1 | 3 |",
		"| storage output space | lost | 1 | 1 | 1 | 3 |",
		"| storage row | newly supported | 2 | 2 | 2 | 6 |",
		"| storage row | lost | 2 | 2 | 2 | 6 |",
		"| declaration bound | newly supported | 0 | 0 | 0 | 0 |",
		"| declaration bound | lost | 0 | 0 | 0 | 0 |",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the report does not state %q:\n%s", want, text)
		}
	}
}

// TestRenderStatesARestatedReportedTime holds a declaration's whole reported time
// to comparison. The rendered bound, the verdict and every figure of the
// measurement table stand still while the assumptions behind the bound are
// restated, so only the reported time states the movement.
func TestRenderStatesARestatedReportedTime(t *testing.T) {
	root := captureRoot(t)
	conditional := func(assumption string) complexityqa.Declaration {
		return complexityqa.Declaration{
			File: fileA, Name: "func Known", Line: 3, Bound: conditionalBound(assumption),
		}
	}
	// Both revisions render the same conditional bound and reach the same verdict;
	// only the assumption the bound rests on is restated.
	explain := strings.Replace(realisticExplain, "func Known, line 3: Θ(1)",
		"func Known, line 3: Θ(1) (conditional)", 1)
	writeCapture(t, root, []string{baseHash},
		reportJSON(t, []complexityqa.Declaration{conditional("the caller keeps its slice"), unknown()},
			fixtureFiles()),
		explain, "3", "0")
	writeCapture(t, root, []string{candidateHash},
		reportJSON(t, []complexityqa.Declaration{conditional("the body never appends to it"), unknown()},
			fixtureFiles()),
		explain, "3", "0")
	doc, err := reconciled(root)
	if err != nil {
		t.Fatalf("reconciled: %v", err)
	}
	text, err := render(doc)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	for _, want := range []string{
		"| declaration reported time | reported time changed | 1 | 1 | 1 | 3 |",
		"| group1 | net | " + strings.Repeat("0 | ", 14) + "0 |",
		"| declaration bound | newly supported | 0 | 0 | 0 | 0 |",
		"| declaration bound | lost | 0 | 0 | 0 | 0 |",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the report does not state %q:\n%s", want, text)
		}
	}
	for _, unwanted := range []string{"established to unknown", "bound changed", "declaration verdict |"} {
		if strings.Contains(text, unwanted) {
			t.Errorf("the report states %q although the bound and the verdict stood still:\n%s", unwanted, text)
		}
	}
}

// TestSameCorpusRefusesUnequalFileLists refuses a reconciliation whose two sides
// did not measure the same files, even where every declaration key agrees: a file
// one run selected and the other treated as context carries different
// declarations, so the difference is a difference in the input and not a movement.
func TestSameCorpusRefusesUnequalFileLists(t *testing.T) {
	valid := []complexityqa.Declaration{known(), unknown()}
	cases := []struct {
		name    string
		files   []checkreport.File
		explain string
		want    string
	}{
		{
			name: "one revision lists a file the other does not",
			files: []checkreport.File{
				{Path: fileA, Selected: true},
				{Path: fileB, Selected: false, Imports: 1},
				{Path: "/root/pkg/c.go", Selected: false, Imports: 0},
			},
			// The third file supplied context and had nothing to state, so it is
			// listed and silent: the run still names every file the report loaded.
			explain: strings.Replace(realisticExplain, "  "+fileB+"\n", "  "+fileB+"\n  /root/pkg/c.go\n", 1),
			want:    "list 2 and 3 file(s)",
		},
		{
			name: "the same position names a different file",
			files: []checkreport.File{
				{Path: fileA, Selected: true},
				{Path: "/root/pkg/c.go", Selected: false, Imports: 0},
			},
			explain: strings.ReplaceAll(realisticExplain, fileB, "/root/pkg/c.go"),
			want:    "did not measure the same input",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := captureRoot(t)
			writeCapture(t, root, []string{baseHash}, reportJSON(t, valid, fixtureFiles()), realisticExplain, "3", "0")
			writeCapture(t, root, []string{candidateHash}, reportJSON(t, valid, testCase.files),
				testCase.explain, "3", "0")
			base, err := load(root, baseHash)
			if err != nil {
				t.Fatalf("load base: %v", err)
			}
			candidate, err := load(root, candidateHash)
			if err != nil {
				t.Fatalf("load candidate: %v", err)
			}
			err = sameCorpus(base, candidate)
			if err == nil {
				t.Fatalf("sameCorpus accepted two revisions that measured different files, want a mention of %q",
					testCase.want)
			}
			if !strings.Contains(err.Error(), testCase.want) {
				t.Errorf("sameCorpus = %v, want a mention of %q", err, testCase.want)
			}
		})
	}
}

// TestRenderQualifiesADirtyToolRun holds the report to the qualification a dirty
// working tree carries: Git reported changes over the tool's source scope, while
// the blob IDs still identify the script and the binary. The clean run states the
// condition Git reports and no more.
func TestRenderQualifiesADirtyToolRun(t *testing.T) {
	root := captureRoot(t)
	check := reportJSON(t, []complexityqa.Declaration{known(), unknown()}, fixtureFiles())
	writeCapture(t, root, []string{baseHash, candidateHash}, check, realisticExplain, "3", "0")
	clean, err := render(mustReconciled(t, root))
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if want := "clean over tools/measure, internal, go.mod and go.sum"; !strings.Contains(clean, want) {
		t.Errorf("the report does not state %q:\n%s", want, clean)
	}
	if strings.Contains(clean, "Git reported changes") {
		t.Errorf("a clean run states a dirty tool qualification:\n%s", clean)
	}

	writeToolState(t, root, "head\t"+headHash+"\nstate\tdirty\nscript\t"+scriptBlob+
		"\nreconciler\t"+toolBlob+"\n")
	dirty, err := render(mustReconciled(t, root))
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	for _, want := range []string{
		"dirty over tools/measure, internal, go.mod and go.sum",
		"Git reported changes over tools/measure, internal, go.mod and go.sum",
		"Local sources\nare retained to reproduce this run",
		"the changes may not affect either",
	} {
		if !strings.Contains(dirty, want) {
			t.Errorf("the report does not state %q:\n%s", want, dirty)
		}
	}
	if strings.Contains(dirty, "clean over tools/measure") {
		t.Errorf("a dirty run states a clean tool tree:\n%s", dirty)
	}
}

// mustReconciled loads and validates one capture, failing the test when it does.
func mustReconciled(t *testing.T, root string) document {
	t.Helper()
	doc, err := reconciled(root)
	if err != nil {
		t.Fatalf("reconciled: %v", err)
	}
	return doc
}

// TestLoadToolStateRefusesAnUnnamedTool holds the capture's provenance to its
// shape: four figures in order, nothing else. A missing, unparseable or reordered
// statement of the tool's own state names no bytes, so the reconciliation is
// refused rather than stated over an unknown tool.
func TestLoadToolStateRefusesAnUnnamedTool(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    string
	}{
		{name: "an empty file", content: "", want: "states 0 line(s)"},
		{name: "a line without a pair",
			content: "head " + headHash + "\nstate\tclean\nscript\t" + scriptBlob + "\nreconciler\t" +
				toolBlob + "\n",
			want: "the head figure"},
		{name: "an unknown figure", content: "branch\tmain\nstate\tclean\nscript\t" + scriptBlob +
			"\nreconciler\t" + toolBlob + "\n", want: "the head figure"},
		{name: "a fifth line", content: fixtureToolState() + "branch\tmain\n", want: "states 5 line(s)"},
		{name: "a missing figure", content: strings.Replace(fixtureToolState(), "state\tclean\n", "", 1),
			want: "states 3 line(s)"},
		{name: "the figures out of order", content: "state\tclean\nhead\t" + headHash + "\nscript\t" +
			scriptBlob + "\nreconciler\t" + toolBlob + "\n", want: "the head figure"},
		{name: "an abbreviated head", content: strings.Replace(fixtureToolState(), headHash, "ddddddd", 1),
			want: "not a full Git object ID"},
		{name: "an abbreviated script", content: strings.Replace(fixtureToolState(), scriptBlob, "e", 1),
			want: "not a full Git object ID"},
		{name: "an empty value", content: strings.Replace(fixtureToolState(), "state\tclean", "state\t", 1),
			want: "the state figure"},
		{name: "an unknown tool condition", content: strings.Replace(fixtureToolState(), "clean", "pristine", 1),
			want: "neither clean nor dirty"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := captureRoot(t)
			writeToolState(t, root, testCase.content)
			_, err := loadToolState(filepath.Join(root, toolStateFile))
			if err == nil {
				t.Fatalf("loadToolState accepted the tool state, want a mention of %q", testCase.want)
			}
			if !strings.Contains(err.Error(), testCase.want) {
				t.Errorf("loadToolState = %v, want a mention of %q", err, testCase.want)
			}
		})
	}
}

// TestLoadToolStateReadsBothConditions holds the two conditions a run states:
// the commit, the condition and the two object IDs, read as they are stated.
func TestLoadToolStateReadsBothConditions(t *testing.T) {
	for _, condition := range []string{"clean", "dirty"} {
		t.Run(condition, func(t *testing.T) {
			root := captureRoot(t)
			writeToolState(t, root, "head\t"+headHash+"\nstate\t"+condition+"\nscript\t"+scriptBlob+
				"\nreconciler\t"+toolBlob+"\n")
			state, err := loadToolState(filepath.Join(root, toolStateFile))
			if err != nil {
				t.Fatalf("loadToolState: %v", err)
			}
			if state.head != headHash || state.state != condition ||
				state.scriptBlob != scriptBlob || state.toolBlob != toolBlob {
				t.Errorf("tool state = %+v", state)
			}
		})
	}
}

func TestRenderQualifiesAnUnpinnedEnvironment(t *testing.T) {
	root := captureRoot(t)
	check := reportJSON(t, []complexityqa.Declaration{known(), unknown()}, fixtureFiles())
	writeCapture(t, root, []string{baseHash, candidateHash}, check, realisticExplain, "3", "0")
	doc, err := reconciled(root)
	if err != nil {
		t.Fatalf("reconciled: %v", err)
	}
	doc.settings.goVersion = "go1.28.0"
	doc.settings.platform = "Linux/amd64"
	text, err := render(doc)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(text, "differs from the pinned baseline") {
		t.Errorf("the report does not qualify the environment:\n%s", text)
	}
}

// reconciled loads and validates both sides of one capture the way run does,
// without writing.
func reconciled(root string) (document, error) {
	base, err := load(root, baseHash)
	if err != nil {
		return document{}, err
	}
	candidate, err := load(root, candidateHash)
	if err != nil {
		return document{}, err
	}
	if err := sameCorpus(base, candidate); err != nil {
		return document{}, err
	}
	fingerprints, err := loadFingerprints(root)
	if err != nil {
		return document{}, err
	}
	tool, err := loadToolState(filepath.Join(root, toolStateFile))
	if err != nil {
		return document{}, err
	}
	return document{
		settings: settings{
			capture: root, base: baseHash, candidate: candidateHash, corpus: corpusHash,
			goVersion: baselineGo, platform: baselinePlatform,
		},
		base: base, candidate: candidate, fingerprints: fingerprints, tool: tool,
	}, nil
}
