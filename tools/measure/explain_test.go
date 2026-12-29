package main

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/checkreport"
)

// The fixtures restate the shape the report actually prints: a model note, one
// directory header per target, one section per selected file, storage rows and
// statements at exactly four spaces, and a context file whose header wrapped.

const (
	fileA = "/root/pkg/a.go"
	fileB = "/root/pkg/b.go"
)

// realisticExplain is one selected file with a proved declaration, an unsupported
// one, a statement nested deeper than the depth this measurement counts, and a
// context file whose limitations header wrapped onto its own line.
const realisticExplain = `Note: Bounds are inclusive per call or execution. Active non-test files are type-checked
      together in each directory. Imports are not loaded.
Package files in /root/pkg:
  /root/pkg/a.go
  /root/pkg/b.go
` + fileA + `
  func Known, line 3: Θ(1)
    the body performs only supported constant-time operations
    statement, line 4:2: Θ(1)
      return of supported scalar values
    additional space: Θ(1) per invocation
    output space: Θ(1) per invocation
    space evidence:
        a fixed logical call frame
  func Unknown, line 8: unknown
    Unknown is not a supported constant-time function
    statement, line 9:2: unknown
      statement, line 9:9: unknown
        expression, line 9:12: Θ(1)
` + fileB + `: analyzed with
limitations:
    imports were not loaded: fmt
`

func listed() []checkreport.File {
	return []checkreport.File{
		{Path: fileA, Selected: true, Imports: 0},
		{Path: fileB, Selected: false, Imports: 1},
	}
}

func TestParseExplainReadsRealisticRun(t *testing.T) {
	run, err := parseExplain([]byte(realisticExplain), listed())
	if err != nil {
		t.Fatalf("parseExplain: %v", err)
	}
	if want := []string{fileA}; !slices.Equal(run.sections, want) {
		t.Errorf("sections = %v, want %v", run.sections, want)
	}
	if len(run.decls) != 2 {
		t.Errorf("declarations = %d, want 2", len(run.decls))
	}
	known := run.decls[declarationKey(fileA, "func Known", 3)]
	if known.Bound != "Θ(1)" {
		t.Errorf("Known bound = %q, want Θ(1)", known.Bound)
	}
	if known.Identity != fileA+":3 func Known" {
		t.Errorf("Known identity = %q", known.Identity)
	}
	if len(known.Space) != 2 {
		t.Errorf("Known space = %v, want two measures", known.Space)
	}
	if known.Space["additional space"] != "Θ(1)" || known.Space["output space"] != "Θ(1)" {
		t.Errorf("Known space measures = %v", known.Space)
	}
	// The statement one depth deeper belongs to a nested target this measurement
	// does not count.
	if len(run.stmts) != 2 {
		t.Errorf("statements = %d, want 2: %v", len(run.stmts), sortedStrings(run.stmts))
	}
	if _, ok := run.stmts[statementKey(fileA, 9, 9)]; ok {
		t.Error("a statement at six spaces was counted")
	}
	if _, ok := run.stmts[statementKey(fileA, 4, 2)]; !ok {
		t.Error("the statement at four spaces is missing")
	}
}

func TestParseExplainRefusesUnreadableEvidence(t *testing.T) {
	cases := []struct {
		name  string
		files []checkreport.File
		text  string
		want  string
	}{
		{
			name:  "a file the check run does not list",
			files: listed(),
			text:  strings.ReplaceAll(realisticExplain, fileA, "/root/pkg/other.go"),
			want:  "neither a listed file nor a limitations header",
		},
		{
			name: "a selected file that states no section",
			files: []checkreport.File{
				{Path: fileA, Selected: true},
				{Path: fileB, Selected: true},
			},
			text: realisticExplain,
			want: "no section for 1 selected file",
		},
		{
			name:  "a context file stated as a section",
			files: listed(),
			text:  strings.Replace(realisticExplain, fileB+": analyzed with\nlimitations:\n", fileB+"\n", 1),
			want:  "which the check run lists as context only",
		},
		{
			name:  "a repeated section",
			files: listed(),
			text:  realisticExplain + fileA + "\n",
			want:  "more than one section",
		},
		{
			name:  "a repeated declaration",
			files: listed(),
			text: strings.Replace(realisticExplain, "  func Unknown, line 8: unknown",
				"  func Known, line 3: Θ(1)\n  func Unknown, line 8: unknown", 1),
			want: "reported twice",
		},
		{
			name:  "a declaration with no line number",
			files: listed(),
			text:  strings.Replace(realisticExplain, "func Known, line 3:", "func Known, line third:", 1),
			want:  "malformed",
		},
		{
			name:  "a declaration on line zero",
			files: listed(),
			text:  strings.Replace(realisticExplain, "func Known, line 3:", "func Known, line 0:", 1),
			want:  "states no line number",
		},
		{
			name:  "a statement at position zero",
			files: listed(),
			text:  strings.Replace(realisticExplain, "statement, line 4:2:", "statement, line 0:0:", 1),
			want:  "states no position",
		},
		{
			name:  "an empty bound expression",
			files: listed(),
			text:  strings.Replace(realisticExplain, "func Known, line 3: Θ(1)", "func Known, line 3: Θ()", 1),
			want:  "which no result renders",
		},
		{
			name:  "a declaration with no bound",
			files: listed(),
			text:  strings.Replace(realisticExplain, "func Known, line 3: Θ(1)", "func Known, line 3:", 1),
			want:  "malformed",
		},
		{
			name:  "a declaration bound no result renders",
			files: listed(),
			text:  strings.Replace(realisticExplain, "func Known, line 3: Θ(1)", "func Known, line 3: quick", 1),
			want:  "which no result renders",
		},
		{
			name:  "a statement with no column",
			files: listed(),
			text:  strings.Replace(realisticExplain, "statement, line 4:2:", "statement, line 4:", 1),
			want:  "malformed",
		},
		{
			name:  "a repeated statement",
			files: listed(),
			text: strings.Replace(realisticExplain, "    statement, line 4:2: Θ(1)\n",
				"    statement, line 4:2: Θ(1)\n    statement, line 4:2: Θ(1)\n", 1),
			want: "reported twice",
		},
		{
			name:  "a storage row with no declaration above it",
			files: listed(),
			text:  "Package files in /root/pkg:\n  " + fileA + "\n" + fileA + "\n    additional space: Θ(1) per invocation\n",
			want:  "no declaration above it",
		},
		{
			name:  "one half of a storage pair",
			files: listed(),
			text:  strings.Replace(realisticExplain, "    output space: Θ(1) per invocation\n", "", 1),
			want:  "additional space without output space",
		},
		{
			name:  "a storage bound no measure renders",
			files: listed(),
			text:  strings.Replace(realisticExplain, "additional space: Θ(1) per invocation", "additional space: small per invocation", 1),
			want:  "which no measure renders",
		},
		{
			name:  "a storage bound with no per-invocation scope",
			files: listed(),
			text:  strings.Replace(realisticExplain, "additional space: Θ(1) per invocation", "additional space: Θ(1)", 1),
			want:  "which no measure states per invocation",
		},
		{
			name:  "a storage measure that states unknown",
			files: listed(),
			text:  strings.Replace(realisticExplain, "additional space: Θ(1) per invocation", "additional space: unknown per invocation", 1),
			want:  "no supported storage measure",
		},
		{
			name:  "a storage measure that states two cases",
			files: listed(),
			text:  strings.Replace(realisticExplain, "output space: Θ(1) per invocation", "output space: two established cases per invocation", 1),
			want:  "no supported storage measure",
		},
		{
			name:  "a solitary storage measure with no working pair",
			files: listed(),
			text: strings.Replace(realisticExplain,
				"    additional space: Θ(1) per invocation\n    output space: Θ(1) per invocation\n",
				"    total space: Θ(1) per invocation\n", 1),
			want: "with no additional or output space",
		},
		{
			name:  "two storage measures that exclude one another",
			files: listed(),
			text: strings.Replace(realisticExplain, "    space evidence:\n",
				"    total space: Θ(1) per invocation\n    cumulative allocation: Θ(1) per invocation\n    space evidence:\n", 1),
			want: "together, which no proof states",
		},
		{
			name:  "a measured row outside every selected section",
			files: listed(),
			text:  realisticExplain + "    statement, line 1:1: Θ(1)\n",
			want:  "sits outside every selected section",
		},
		{
			name:  "a limitations header for a file the check run does not list",
			files: listed(),
			text:  strings.Replace(realisticExplain, fileB+": analyzed with", "/root/pkg/other.go: analyzed with", 1),
			want:  "states limitations for",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := parseExplain([]byte(testCase.text), testCase.files)
			if err == nil {
				t.Fatalf("parseExplain accepted input it should refuse, want a mention of %q", testCase.want)
			}
			if !strings.Contains(err.Error(), testCase.want) {
				t.Errorf("parseExplain = %v, want a mention of %q", err, testCase.want)
			}
		})
	}
}

func TestValidBound(t *testing.T) {
	cases := []struct {
		name  string
		bound string
		ok    bool
	}{
		{"established", "Θ(1)", true},
		{"conditional", "Θ(1 + n) (conditional)", true},
		{"upper bound", "O(n)", true},
		{"unknown", "unknown", true},
		{"two cases", "two established cases", true},
		{"no relation", "(1)", false},
		{"bare expression", "1", false},
		{"dangling conditional", "Θ(1) (conditional", false},
		{"empty expression", "Θ()", false},
		{"blank expression", "Θ(   )", false},
		{"empty", "", false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := validBound(testCase.bound); got != testCase.ok {
				t.Errorf("validBound(%q) = %v, want %v", testCase.bound, got, testCase.ok)
			}
		})
	}
}

func TestDeclarationHeaderKeepsTheFuncPrefix(t *testing.T) {
	// The check report names a method with its receiver and the "func " the report
	// prints, so the explain header must be read whole or the two never meet.
	found := declarationHeader.FindStringSubmatch("  func (*runner) packageSection, line 113: unknown")
	if found == nil {
		t.Fatal("the declaration header did not match a method")
	}
	if want := "func (*runner) packageSection"; found[1] != want {
		t.Errorf("label = %q, want %q", found[1], want)
	}
}

func TestDirectionOfNamesEveryMovement(t *testing.T) {
	cases := []struct {
		name   string
		before string
		after  string
		want   string
	}{
		{"unchanged", "Θ(1)", "Θ(1)", ""},
		{"unknown to established", "unknown", "Θ(1)", "unknown to established"},
		{"unknown to conditional", "unknown", "Θ(1) (conditional)", "unknown to conditional"},
		{"established to unknown", "Θ(1)", "unknown", "established to unknown"},
		{"conditional to unknown", "Θ(1) (conditional)", "unknown", "conditional to unknown"},
		{"established to conditional", "Θ(1)", "Θ(1) (conditional)", "established to conditional"},
		{"conditional to established", "Θ(1) (conditional)", "Θ(1)", "conditional to established"},
		{"changed expression", "Θ(1)", "Θ(1 + n)", "bound changed"},
		{"case heading appears", "unknown", "two established cases", "unknown to no single bound"},
		{"case heading leaves", "two established cases", "Θ(1)", "no single bound to established"},
		{"case heading to conditional", "two conditional cases", "Θ(1) (conditional)", "no single bound to conditional"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := directionOf(testCase.before, testCase.after); got != testCase.want {
				t.Errorf("directionOf(%q, %q) = %q, want %q", testCase.before, testCase.after, got, testCase.want)
			}
		})
	}
}

// side builds one side of a comparison from the two populations a group measures.
func side(decls, stmts map[string]record) evidence {
	return evidence{parsed: explainRun{decls: decls, stmts: stmts}}
}

func records(keys ...string) map[string]record {
	found := map[string]record{}
	for _, key := range keys {
		found[key] = record{Identity: key, Bound: "Θ(1)"}
	}
	return found
}

func TestMovementsRefuseDifferentKeySets(t *testing.T) {
	cases := []struct {
		name            string
		base, candidate evidence
		want            string
	}{
		{
			name:      "a declaration one revision does not measure",
			base:      side(records("a"), nil),
			candidate: side(records("a", "b"), nil),
			want:      "describe 1 and 2 records",
		},
		{
			name:      "an equal set with one declaration measured by one revision only",
			base:      side(records("a", "b"), nil),
			candidate: side(records("a", "c"), nil),
			want:      "measured by one revision only",
		},
		{
			name:      "a statement one revision does not measure",
			base:      side(records("a"), records("4:2")),
			candidate: side(records("a"), records("9:2")),
			want:      "measured by one revision only",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, _, err := movements(testCase.base, testCase.candidate); err == nil {
				t.Fatalf("movements accepted two revisions that measured different records, "+
					"want a mention of %q", testCase.want)
			} else if !strings.Contains(err.Error(), testCase.want) {
				t.Errorf("movements = %v, want a mention of %q", err, testCase.want)
			}
		})
	}
}

// TestMovementsCountBothDirectionsOfOneSwap holds a comparison to two swaps that
// leave every total unchanged: the proof moves to the record that lost it, in the
// declarations and in the statements at once.
func TestMovementsCountBothDirectionsOfOneSwap(t *testing.T) {
	base := side(
		map[string]record{
			"d": {Identity: "d", Bound: "unknown"},
			"e": {Identity: "e", Bound: "Θ(1)"},
		},
		map[string]record{
			"4:2": {Identity: "4:2", Bound: "unknown"},
			"9:2": {Identity: "9:2", Bound: "Θ(1)"},
		},
	)
	swapped := side(
		map[string]record{
			"d": {Identity: "d", Bound: "Θ(1)"},
			"e": {Identity: "e", Bound: "unknown"},
		},
		map[string]record{
			"4:2": {Identity: "4:2", Bound: "Θ(1)"},
			"9:2": {Identity: "9:2", Bound: "unknown"},
		},
	)
	counts, totals, err := movements(base, swapped)
	if err != nil {
		t.Fatalf("movements: %v", err)
	}
	// A report that read totals would call this no change at all, so each direction
	// is counted beside the other and nothing else moves.
	if len(counts) != 4 {
		t.Errorf("movements = %+v, want the two directions of each population and nothing else", counts)
	}
	for _, key := range []movementKey{
		{"declaration bound", "unknown to established"},
		{"declaration bound", "established to unknown"},
		{"statement bound", "unknown to established"},
		{"statement bound", "established to unknown"},
	} {
		if counts[key] != 1 {
			t.Errorf("movements[%+v] = %d, want 1", key, counts[key])
		}
	}
	for domain, want := range map[string]gross{
		"declaration bound": {gained: 1, lost: 1},
		"statement bound":   {gained: 1, lost: 1},
		"storage row":       {},
	} {
		if totals[domain] != want {
			t.Errorf("gross %s = %+v, want %+v", domain, totals[domain], want)
		}
	}
}

// TestMovementsCountAVerdictApartFromItsBound holds a budget verdict to its own
// domain: a verdict compares a bound against a budget, so either one can move
// while the other stands still.
func TestMovementsCountAVerdictApartFromItsBound(t *testing.T) {
	was := map[string]record{"d": {Identity: "d", Bound: "Θ(1)", Verdict: "within"}}
	cases := []struct {
		name string
		now  map[string]record
		want map[movementKey]int
	}{
		{
			name: "a bound that moved under a verdict that stands still",
			now:  map[string]record{"d": {Identity: "d", Bound: "Θ(1 + n)", Verdict: "within"}},
			want: map[movementKey]int{{Domain: "declaration bound", Movement: "bound changed"}: 1},
		},
		{
			name: "a verdict that moved under a bound that stands still",
			now:  map[string]record{"d": {Identity: "d", Bound: "Θ(1)", Verdict: "over"}},
			want: map[movementKey]int{{Domain: "declaration verdict", Movement: "within to over"}: 1},
		},
		{
			name: "a verdict only one revision states",
			now:  map[string]record{"d": {Identity: "d", Bound: "Θ(1)"}},
			want: map[movementKey]int{},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			counts, _, err := movements(side(was, nil), side(testCase.now, nil))
			if err != nil {
				t.Fatalf("movements: %v", err)
			}
			if !maps.Equal(counts, testCase.want) {
				t.Errorf("movements = %+v, want %+v", counts, testCase.want)
			}
		})
	}
}

// TestMovementsCountARestatedTimeUnderAStillBound holds a declaration's whole
// reported time to comparison. The rendered bound is what a reader sees, and it
// stands still here while the payload behind it is restated.
func TestMovementsCountARestatedTimeUnderAStillBound(t *testing.T) {
	time := checkreport.Time{
		Kind: "Θ", Growth: "constant", Expression: "1", Certainty: "established",
		Dimensions: []checkreport.Dimension{}, Assumptions: []string{}, Evidence: []string{"a fixed frame"},
	}
	restated := time
	restated.Assumptions = []string{"the caller keeps its slice"}
	cases := []struct {
		name string
		was  record
		now  record
		want string
	}{
		{
			name: "an unchanged time",
			was:  record{Bound: "Θ(1)", Time: time},
			now:  record{Bound: "Θ(1)", Time: time},
		},
		{
			name: "restated assumptions under the same bound",
			was:  record{Bound: "Θ(1)", Time: time},
			now:  record{Bound: "Θ(1)", Time: restated},
			want: "reported time changed",
		},
		{
			name: "a bound that moved states no time movement",
			was:  record{Bound: "Θ(1)", Time: time},
			now:  record{Bound: "Θ(1 + n)", Time: restated},
		},
		{
			name: "an unsupported time states nothing",
			was:  record{Bound: "unknown"},
			now:  record{Bound: "unknown", Time: time},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			counts, _, err := movements(side(map[string]record{"d": testCase.was}, nil),
				side(map[string]record{"d": testCase.now}, nil))
			if err != nil {
				t.Fatalf("movements: %v", err)
			}
			changed := counts[movementKey{"declaration reported time", "reported time changed"}]
			if testCase.want == "" {
				if changed != 0 {
					t.Errorf("movements = %+v, want no time movement", counts)
				}
				return
			}
			if changed != 1 || len(counts) != 1 {
				t.Errorf("movements = %+v, want one %q and nothing else", counts, testCase.want)
			}
		})
	}
}

// TestMovementsKeepsAbsentStorageRowsVisible holds a storage measure the two
// revisions do not both carry to its own row, and refuses to net a lost row
// against a gained one.
func TestMovementsKeepsAbsentStorageRowsVisible(t *testing.T) {
	one := func(space map[string]string) map[string]record {
		return map[string]record{"d": {Identity: "d", Space: space}}
	}
	cases := []struct {
		name      string
		before    map[string]string
		after     map[string]string
		want      map[movementKey]int
		wantGross gross
	}{
		{
			name:      "a measure the candidate stopped stating",
			before:    map[string]string{"additional space": "Θ(1)"},
			after:     map[string]string{},
			want:      map[movementKey]int{{Domain: "storage additional space", Movement: "lost"}: 1},
			wantGross: gross{lost: 1},
		},
		{
			name:      "a measure only the candidate states",
			before:    map[string]string{},
			after:     map[string]string{"additional space": "Θ(1)"},
			want:      map[movementKey]int{{Domain: "storage additional space", Movement: "gained"}: 1},
			wantGross: gross{gained: 1},
		},
		{
			name:   "the pair moves to the other measure",
			before: map[string]string{"additional space": "Θ(1)"},
			after:  map[string]string{"output space": "Θ(1)"},
			want: map[movementKey]int{
				{Domain: "storage additional space", Movement: "lost"}: 1,
				{Domain: "storage output space", Movement: "gained"}:   1,
			},
			wantGross: gross{gained: 1, lost: 1},
		},
		{
			name:      "a measure neither revision carries",
			before:    map[string]string{},
			after:     map[string]string{},
			want:      map[movementKey]int{},
			wantGross: gross{},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			counts, totals, err := movements(side(one(testCase.before), nil), side(one(testCase.after), nil))
			if err != nil {
				t.Fatalf("movements: %v", err)
			}
			if !maps.Equal(counts, testCase.want) {
				t.Errorf("movements = %+v, want %+v", counts, testCase.want)
			}
			if totals["storage row"] != testCase.wantGross {
				t.Errorf("storage gross = %+v, want %+v", totals["storage row"], testCase.wantGross)
			}
		})
	}
}

func TestSupportMovementNamesGrossMovementsOnly(t *testing.T) {
	cases := []struct {
		name         string
		before       string
		after        string
		gained, lost bool
	}{
		{"a proof appears", "unknown", "Θ(1)", true, false},
		{"a proof is restated conditionally", "Θ(1)", "Θ(1 + n) (conditional)", false, false},
		{"a conditional proof is lost", "Θ(1) (conditional)", "unknown", false, true},
		{"an established bound changes expression", "Θ(1)", "Θ(1 + n)", false, false},
		{"a case heading arrives", "unknown", "two established cases", false, false},
		{"a case heading leaves", "two established cases", "Θ(1)", true, false},
		{"nothing moves", "Θ(1)", "Θ(1)", false, false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			gained, lost := supportMovement(testCase.before, testCase.after)
			if gained != testCase.gained || lost != testCase.lost {
				t.Errorf("supportMovement(%q, %q) = %t, %t, want %t, %t",
					testCase.before, testCase.after, gained, lost, testCase.gained, testCase.lost)
			}
		})
	}
}
