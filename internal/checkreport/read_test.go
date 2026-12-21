package checkreport_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/checkreport"
	"github.com/hirebrianm/gobigo/internal/complexityqa"
)

// The decoder is verified against documents the real encoder produces: every
// report below is built through complexityqa's aggregation and checkreport.New,
// then marshaled with the same encoder the CLI uses.

const separatorText = "a < b & c > d mid\u2028 line \u2029 break"

// richReport builds one report carrying every entry shape: established, over,
// conditional, unknown and missing findings, a wholly skipped declaration, a
// partially checked one with a missing statement, a type-gap context file, and
// two declarations that repeat one name on one line.
func richReport(t testing.TB) checkreport.Report {
	established := constantBound()
	established.Evidence = []string{established.Evidence[0] + " " + separatorText}
	skipped := complexityqa.Declaration{
		File: "a.go", Line: 10, Name: "(T).Dump", Bound: linearBound(),
		Skip: complexityqa.Skip{Whole: true, Line: 7, Reason: "a debug aid " + separatorText},
	}
	partial := complexityqa.Declaration{
		File: "a.go", Line: 14, Name: "Sum", Bound: linearBound(),
		Skip: complexityqa.Skip{Excluded: []complexityqa.Excluded{{Line: 20, Reason: "intentional " + separatorText}}},
		Statements: []complexityqa.Statement{
			{Line: 20, Bound: linearBound(), Reason: "excluded", Excluded: true},
			{Line: 21, Bound: constantBound(), Reason: "constant work"},
			{Line: 22, Bound: linearBound(), Reason: "a range loop"},
			{Line: 23, Missing: true, Reason: "no rule applies " + separatorText},
		},
	}
	declarations := []complexityqa.Declaration{
		{File: "a.go", Line: 3, Name: "Answer", Bound: established, Reason: "a reason"},
		{File: "a.go", Line: 5, Name: "init", Bound: nestedBound(), Reason: "nested ranges"},
		{File: "a.go", Line: 5, Name: "init", Bound: analysis.Bound{}, Reason: "unsupported construct"},
		{File: "b.go", Line: 8, Name: "Pairs", Bound: triangularBound(), Reason: "dependent pair"},
		skipped,
		partial,
	}
	summary := run(t, selectedBudget(), declarations, 0, 1)
	return checkreport.New(summary, true, []checkreport.File{
		{Path: "a.go", Selected: true, Imports: 2},
		{Path: "b.go", Selected: true, Imports: 0},
		{Path: "c.go", Selected: false, TypeGap: true, Imports: 1},
	})
}

func roundTrip(t *testing.T, data string, want checkreport.Report) {
	t.Helper()
	input := []byte(data)
	got, err := checkreport.Decode(input)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if string(input) != data {
		t.Error("Decode modified its input")
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("decoded report differs from the one encoded:\ngot  %+v\nwant %+v", got, want)
	}
}

func rawSeparators(data string) string {
	return strings.NewReplacer(
		`\u0026`, "&", `\u003c`, "<", `\u003e`, ">", `\u2028`, "\u2028", `\u2029`, "\u2029",
	).Replace(data)
}

func TestDecodeRoundTrip(t *testing.T) {
	report := richReport(t)
	data := marshal(t, report)
	for _, escape := range []string{`\u0026`, `\u003c`, `\u003e`, `\u2028`, `\u2029`} {
		if !strings.Contains(data, escape) {
			t.Fatalf("the CLI encoder left %s unescaped in %s", escape, data)
		}
	}
	indented, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatalf("indent: %v", err)
	}
	variants := []struct {
		name string
		data string
	}{
		{"exact", data},
		{"trailing newline", data + "\n"},
		{"indented", string(indented)},
		// "o" occurs only inside JSON strings here, never in a literal or a
		// structural byte, so escaping it exercises re-escaping safely.
		{"re-escaped", strings.ReplaceAll(data, "o", `\u006f`)},
		{"raw separators", rawSeparators(data)},
	}
	for _, variant := range variants {
		t.Run(variant.name, func(t *testing.T) {
			roundTrip(t, variant.data, report)
		})
	}
}

// TestDecodeGeneratedReports covers the generated reports the decoder must
// preserve: an empty run, a bare-budget run, a file-mode run with a type gap,
// a partial with zero assessed statements, the logarithmic and sequential
// growth classes, and a conditional byte-length pair whose saved sizes the
// decoder validates and a malformed definition refuses.
func TestDecodeGeneratedReports(t *testing.T) {
	t.Run("empty run", func(t *testing.T) {
		report := checkreport.New(run(t, selectedBudget(), nil, 0, 0), false, nil)
		roundTrip(t, marshal(t, report), report)
	})
	t.Run("bare budget", func(t *testing.T) {
		declaration := complexityqa.Declaration{File: "a.go", Line: 3, Name: "Answer", Bound: constantBound()}
		report := checkreport.New(run(t, complexityqa.Budget{}, []complexityqa.Declaration{declaration}, 0, 0),
			false, []checkreport.File{{Path: "a.go", Selected: true}})
		if report.Budget != "none" || report.Findings[0].Verdict != "inconclusive" {
			t.Fatalf("bare report = %+v", report)
		}
		roundTrip(t, marshal(t, report), report)
	})
	t.Run("file mode with a type gap", func(t *testing.T) {
		skipped := complexityqa.Declaration{
			File: "a.go", Line: 9, Name: "Dump", Bound: linearBound(),
			Skip: complexityqa.Skip{Whole: true, Line: 6, Reason: "debug aid"},
		}
		report := checkreport.New(run(t, selectedBudget(), []complexityqa.Declaration{skipped}, 0, 1),
			false, []checkreport.File{{Path: "a.go", Selected: true, TypeGap: true}})
		roundTrip(t, marshal(t, report), report)
	})
	t.Run("partial with zero assessed statements", func(t *testing.T) {
		partial := complexityqa.Declaration{
			File: "a.go", Line: 4, Name: "Sum", Bound: constantBound(),
			Skip: complexityqa.Skip{Excluded: []complexityqa.Excluded{
				{Line: 8, Reason: "first"}, {Line: 9, Reason: "second"},
			}},
			Statements: []complexityqa.Statement{
				{Line: 8, Reason: "excluded", Excluded: true},
				{Line: 9, Reason: "excluded", Excluded: true},
			},
		}
		report := checkreport.New(run(t, selectedBudget(), []complexityqa.Declaration{partial}, 0, 0),
			false, []checkreport.File{{Path: "a.go", Selected: true}})
		if len(report.Partial[0].Assessed) != 0 || report.Statements.Total != 0 || report.Statements.Excluded != 2 {
			t.Fatalf("zero-assessed partial = %+v", report)
		}
		roundTrip(t, marshal(t, report), report)
	})
	t.Run("logarithmic and sequential growth", func(t *testing.T) {
		halving := analysis.Bound{
			Kind: analysis.Theta, Expression: "1 + log₂ N", Growth: analysis.GrowthLogarithmic,
			Dimension: analysis.Dimension{Name: "iterations", Symbol: "N", Definition: "N = max(1, iterations)"},
			Certainty: analysis.CertaintyEstablished,
			Evidence:  []string{"the body halves the input each step"},
		}
		sequential := nestedBound()
		sequential.Growth = analysis.GrowthSequentialRanges
		sequential.Expression = "1 + n + m"
		sequential.Evidence = []string{"each slice is traversed once in sequence"}
		report := checkreport.New(run(t, selectedBudget(), []complexityqa.Declaration{
			{File: "a.go", Line: 2, Name: "Halve", Bound: halving},
			{File: "a.go", Line: 9, Name: "Scan", Bound: sequential},
		}, 0, 0), false, []checkreport.File{{Path: "a.go", Selected: true}})
		if report.Findings[0].Time.Growth != "logarithmic" || report.Findings[1].Time.Growth != "sequential" {
			t.Fatalf("growth classes = %+v", report.Findings)
		}
		roundTrip(t, marshal(t, report), report)
	})
	t.Run("conditional byte-length pair", func(t *testing.T) {
		bytePair := analysis.Bound{
			Kind:       analysis.Theta,
			Expression: "1 + n + m",
			Growth:     analysis.GrowthSequentialRanges,
			Dimension: analysis.Dimension{
				Name: "text", Symbol: "n", Definition: "n = len(text) in bytes",
			},
			InnerDimension: analysis.Dimension{
				Name: "data", Symbol: "m", Definition: "m = len(data) in bytes",
			},
			Certainty:   analysis.CertaintyConditional,
			Assumptions: []string{"each scan takes constant time per byte"},
			Evidence:    []string{"each string is scanned once in sequence"},
		}
		report := checkreport.New(run(t, selectedBudget(), []complexityqa.Declaration{
			{File: "a.go", Line: 9, Name: "Scan", Bound: bytePair},
		}, 0, 0), false, []checkreport.File{{Path: "a.go", Selected: true}})
		if report.Findings[0].Time.Growth != "sequential" || report.Findings[0].Verdict != "inconclusive" {
			t.Fatalf("byte-length pair finding = %+v", report.Findings[0])
		}
		roundTrip(t, marshal(t, report), report)

		// The same document with one definition malformed: the sizes no longer
		// agree with the growth class, so the decoder refuses the bound.
		full := marshal(t, report)
		malformed := strings.Replace(full, `"definition":"n = len(text) in bytes"`, `"definition":"n = length(text) in bytes"`, 1)
		if malformed == full {
			t.Fatalf("the byte-length definition is not in the document: %s", full)
		}
		if got, err := checkreport.Decode([]byte(malformed)); err == nil {
			t.Fatalf("Decode accepted a malformed byte-length definition: %+v", got)
		}
	})
}

// TestDecodeRejectsMalformed covers the structural refusals: documents that
// are not exactly one well-formed gobigo.check/v1 object.
func TestDecodeRejectsMalformed(t *testing.T) {
	report := richReport(t)
	full := marshal(t, report)
	refuse := func(name, data string) {
		t.Run(name, func(t *testing.T) {
			got, err := checkreport.Decode([]byte(data))
			if err == nil {
				t.Fatalf("Decode accepted %q and returned %+v", data, got)
			}
			if !reflect.DeepEqual(got, checkreport.Report{}) {
				t.Errorf("rejected decode returned %+v, want the zero Report", got)
			}
		})
	}
	refuse("empty", "")
	refuse("garbage", "not json")
	refuse("truncated", full[:len(full)/2])
	refuse("two documents", full+" "+full)
	refuse("top-level null", "null")
	refuse("top-level list", "[]")
	refuse("top-level string", `"gobigo.check/v1"`)
	refuse("invalid utf-8", `{"schema":"a\xffb"}`)
	refuse("duplicate top-level key", `{"schema":"gobigo.check/v1","schema":"gobigo.check/v1"}`)
	refuse("duplicate nested key", strings.Replace(full, `"total":3`, `"total":3,"total":3`, 1))
	refuse("mis-cased top-level key", strings.Replace(full, `"schema":`, `"Schema":`, 1))
	refuse("mis-cased nested key", upperMember(t, full, "findings", 0, "verdict"))
	refuse("unknown top-level member", withMember(t, full, 1, "extra"))
	refuse("unknown nested member", withMember(t, full, 1, "findings", 0, "extra"))
	refuse("null scalar", withMember(t, full, nil, "mode"))
	refuse("null slice", withMember(t, full, nil, "files"))
	refuse("null nested scalar", withMember(t, full, nil, "findings", 0, "time", "expression"))
	refuse("fractional line", withMember(t, full, 1.5, "findings", 0, "line"))
	refuse("string count", withMember(t, full, "3", "counts", "evaluated"))
	refuse("boolean selected", withMember(t, full, "yes", "files", 0, "selected"))
	refuse("overflowing count", withMember(t, full, 1e23, "counts", "evaluated"))
	for _, key := range []string{"schema", "mode", "budget", "outcome", "counts", "statements",
		"type_gaps", "files", "findings", "skipped", "partial"} {
		refuse("missing "+key, withoutMember(t, full, key))
	}
	refuse("missing nested member", withoutMember(t, full, "findings", 0, "time", "expression"))
	refuse("missing counts member", withoutMember(t, full, "counts", "within"))
}

// TestDecodeRejectsInconsistency covers the semantic refusals: documents whose
// vocabularies, files, identities, times, verdicts, counts or outcome do not
// hold together.
func TestDecodeRejectsInconsistency(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(report *checkreport.Report)
	}{
		{"schema version", func(r *checkreport.Report) { r.Schema = "gobigo.check/v2" }},
		{"empty schema", func(r *checkreport.Report) { r.Schema = "" }},
		{"mode vocabulary", func(r *checkreport.Report) { r.Mode = "global" }},
		{"budget vocabulary", func(r *checkreport.Report) { r.Budget = "linear" }},
		{"outcome vocabulary", func(r *checkreport.Report) { r.Outcome = "failed" }},
		{"outcome contradicts findings", func(r *checkreport.Report) { r.Outcome = "pass" }},
		{"verdict vocabulary", func(r *checkreport.Report) { r.Findings[0].Verdict = "ok" }},
		{"verdict contradicts time", func(r *checkreport.Report) { r.Findings[0].Verdict = "over" }},
		{"unknown finding claimed within", func(r *checkreport.Report) { r.Findings[2].Verdict = "within" }},
		{"counts evaluated", func(r *checkreport.Report) { r.Counts.Evaluated-- }},
		{"swapped verdicts preserve totals", func(r *checkreport.Report) {
			r.Findings[0].Verdict, r.Findings[1].Verdict = r.Findings[1].Verdict, r.Findings[0].Verdict
		}},
		{"partial without a directive", func(r *checkreport.Report) {
			r.Partial[0].Excluded = []checkreport.Excluded{}
			r.Statements.Excluded = 0
		}},
		{"counts within", func(r *checkreport.Report) { r.Counts.Within++ }},
		{"counts established", func(r *checkreport.Report) { r.Counts.Established-- }},
		{"counts unknown", func(r *checkreport.Report) { r.Counts.Unknown += 2 }},
		{"statements total", func(r *checkreport.Report) { r.Statements.Total++ }},
		{"statements missing", func(r *checkreport.Report) { r.Statements.Missing-- }},
		{"statements excluded", func(r *checkreport.Report) { r.Statements.Excluded = 0 }},
		{"type gaps", func(r *checkreport.Report) { r.TypeGaps++ }},
		{"negative type gaps", func(r *checkreport.Report) { r.TypeGaps = -1; r.Files[2].TypeGap = false }},
		{"duplicate file", func(r *checkreport.Report) { r.Files = append(r.Files, r.Files[0]) }},
		{"empty file path", func(r *checkreport.Report) { r.Files[1].Path = "" }},
		{"negative imports", func(r *checkreport.Report) { r.Files[0].Imports = -1 }},
		{"unselected file in file mode", func(r *checkreport.Report) { r.Mode = "file"; r.Files[2].Selected = false }},
		{"declaration in context file", func(r *checkreport.Report) { r.Findings[0].File = "c.go" }},
		{"declaration in unknown file", func(r *checkreport.Report) { r.Findings[0].File = "zz.go" }},
		{"blank name", func(r *checkreport.Report) { r.Findings[0].Name = "  " }},
		{"zero line", func(r *checkreport.Report) { r.Findings[0].Line = 0 }},
		{"negative line", func(r *checkreport.Report) { r.Skipped[0].DirectiveLine = -3 }},
		{"time kind", func(r *checkreport.Report) { r.Findings[0].Time.Kind = "omega" }},
		{"time growth", func(r *checkreport.Report) { r.Findings[0].Time.Growth = "quadratic" }},
		{"time certainty", func(r *checkreport.Report) { r.Findings[0].Time.Certainty = "certain" }},
		{"established with assumptions", func(r *checkreport.Report) { r.Findings[3].Time.Certainty = "established" }},
		{"conditional without assumptions", func(r *checkreport.Report) { r.Findings[3].Time.Assumptions = []string{} }},
		{"unknown growth with formula", func(r *checkreport.Report) { r.Findings[0].Time.Growth = "unknown" }},
		{"unknown time with evidence", func(r *checkreport.Report) { r.Findings[2].Time.Evidence = []string{"a rule"} }},
		{"empty expression", func(r *checkreport.Report) { r.Findings[0].Time.Expression = "" }},
		{"missing evidence", func(r *checkreport.Report) { r.Findings[0].Time.Evidence = []string{} }},
		{"blank evidence", func(r *checkreport.Report) { r.Findings[0].Time.Evidence = []string{" "} }},
		{"size count for class", func(r *checkreport.Report) {
			r.Findings[0].Time.Dimensions = append(r.Findings[0].Time.Dimensions,
				checkreport.Dimension{Name: "ys", Symbol: "m", Definition: "m = len(ys)"})
		}},
		{"growth contradicts expression", func(r *checkreport.Report) {
			r.Findings[0].Time.Growth = "linear"
			r.Findings[0].Time.Dimensions = append(r.Findings[0].Time.Dimensions,
				checkreport.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"})
		}},
		{"blank dimension", func(r *checkreport.Report) { r.Findings[1].Time.Dimensions[0].Name = "" }},
		{"partial without exclusions", func(r *checkreport.Report) { r.Partial[0].Excluded = []checkreport.Excluded{} }},
		{"partial blank name", func(r *checkreport.Report) { r.Partial[0].Name = "" }},
		{"excluded blank reason", func(r *checkreport.Report) { r.Partial[0].Excluded[0].Reason = " " }},
		{"excluded zero line", func(r *checkreport.Report) { r.Partial[0].Excluded[0].Line = 0 }},
		{"assessed zero line", func(r *checkreport.Report) { r.Partial[0].Assessed[0].Line = 0 }},
		{"missing statement with a bound", func(r *checkreport.Report) { r.Partial[0].Assessed[2].Time = r.Partial[0].Assessed[0].Time }},
		{"assessed verdict contradicts time", func(r *checkreport.Report) { r.Partial[0].Assessed[1].Verdict = "within" }},
		{"assessed verdict vocabulary", func(r *checkreport.Report) { r.Partial[0].Assessed[1].Verdict = "fine" }},
		{"skipped blank reason", func(r *checkreport.Report) { r.Skipped[0].Reason = "" }},
		{"conditional with wrong expression", func(r *checkreport.Report) { r.Findings[3].Time.Expression = "1 + n" }},
		{"blank assumption", func(r *checkreport.Report) { r.Findings[3].Time.Assumptions[0] = " " }},
		{"kind o on a known time", func(r *checkreport.Report) { r.Findings[0].Time.Kind = "o" }},
		{"partial time dimension definition", func(r *checkreport.Report) {
			r.Partial[0].Time.Dimensions[0].Definition = "n = len(other)"
		}},
		{"assessed time dimension definition", func(r *checkreport.Report) {
			r.Partial[0].Assessed[1].Time.Dimensions[0].Definition = "n = len(other)"
		}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			mutated := richReport(t)
			testCase.mutate(&mutated)
			if got, err := checkreport.Decode([]byte(marshal(t, mutated))); err == nil {
				t.Fatalf("Decode accepted the mutated report and returned %+v", got)
			}
		})
	}
}

// TestDecodeRejectsTamperedPass records the regression a constant-only passing
// report with a false inconclusive states. A completed check never emits a
// report over an operational gap, so the outcome must be the one Aggregate
// recomputes exactly: a pass cannot be softened into an inconclusive.
func TestDecodeRejectsTamperedPass(t *testing.T) {
	summary := run(t, selectedBudget(), []complexityqa.Declaration{
		{File: "a.go", Line: 3, Name: "Answer", Bound: constantBound(), Reason: "a reason"},
	}, 0, 0)
	report := checkreport.New(summary, false, []checkreport.File{{Path: "a.go", Selected: true}})
	if report.Outcome != "pass" {
		t.Fatalf("fixture outcome = %q, want pass", report.Outcome)
	}
	roundTrip(t, marshal(t, report), report)
	report.Outcome = "inconclusive"
	if got, err := checkreport.Decode([]byte(marshal(t, report))); err == nil {
		t.Fatalf("Decode accepted a passing report claiming inconclusive: %+v", got)
	}
}

// TestDecodeRejectsBlankAssumptionInConditional covers the refusal the formula
// check alone would miss: a conditional linear bound is internally consistent
// in every field except one blank assumption, which only the assumption check
// can catch. A conditional bound is held to the formula test but not to being
// established, so the bound states a real fact and stays inconclusive.
func TestDecodeRejectsBlankAssumptionInConditional(t *testing.T) {
	bound := linearBound()
	bound.Certainty = analysis.CertaintyConditional
	bound.Assumptions = []string{"  "}
	summary := run(t, selectedBudget(), []complexityqa.Declaration{
		{File: "a.go", Line: 3, Name: "Scan", Bound: bound, Reason: "a range loop"},
	}, 0, 0)
	report := checkreport.New(summary, false, []checkreport.File{{Path: "a.go", Selected: true}})
	if report.Findings[0].Verdict != "inconclusive" || report.Outcome != "inconclusive" {
		t.Fatalf("conditional fixture = %+v", report)
	}
	if got, err := checkreport.Decode([]byte(marshal(t, report))); err == nil {
		t.Fatalf("Decode accepted a blank assumption: %+v", got)
	}
}

func TestDecodeFailureReturnsZeroReport(t *testing.T) {
	for _, bad := range []string{"", "null", "[]", `{"schema":`, marshal(t, checkreport.Report{Schema: "x"})} {
		input := []byte(bad)
		if got, err := checkreport.Decode(input); err == nil || !reflect.DeepEqual(got, checkreport.Report{}) {
			t.Errorf("Decode(%q) = %+v, %v; want the zero Report and an error", bad, got, err)
		}
		if string(input) != bad {
			t.Error("Decode modified invalid input")
		}
	}
}

func BenchmarkDecodeReport(b *testing.B) {
	input, err := largeReport()
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		report, err := checkreport.Decode(input)
		if err != nil {
			b.Fatal(err)
		}
		if len(report.Findings) != 10000 {
			b.Fatalf("decoded %d findings, want 10000", len(report.Findings))
		}
	}
}

// Include escaped evidence and both forms of exemption in a CLI-sized report.
func largeReport() ([]byte, error) {
	bounds := []analysis.Bound{constantBound(), linearBound(), nestedBound(), triangularBound()}
	for i := range bounds {
		bounds[i].Evidence = []string{bounds[i].Evidence[0] + " while a < b & b > 0"}
	}
	files := make([]checkreport.File, 0, 40)
	for i := range 40 {
		files = append(files, checkreport.File{Path: fmt.Sprintf("pkg/file%02d.go", i), Selected: true})
	}
	declarations := make([]complexityqa.Declaration, 0, 10002)
	for i := range 10000 {
		declarations = append(declarations, complexityqa.Declaration{
			File: files[i%len(files)].Path, Line: 3 + i, Name: fmt.Sprintf("Work%d", i),
			Bound:  bounds[i%len(bounds)],
			Reason: "the body holds a supported loop",
		})
	}
	declarations = append(declarations,
		complexityqa.Declaration{
			File: "pkg/file00.go", Line: 20003, Name: "Dump", Bound: linearBound(),
			Skip: complexityqa.Skip{Whole: true, Line: 20002, Reason: "a debug aid"},
		},
		complexityqa.Declaration{
			File: "pkg/file01.go", Line: 20007, Name: "Sum", Bound: linearBound(),
			Skip: complexityqa.Skip{Excluded: []complexityqa.Excluded{{Line: 20008, Reason: "intentional"}}},
			Statements: []complexityqa.Statement{
				{Line: 20008, Reason: "excluded", Excluded: true},
				{Line: 20009, Bound: constantBound(), Reason: "constant work"},
				{Line: 20010, Bound: linearBound(), Reason: "a range loop"},
				{Line: 20011, Missing: true, Reason: "no rule applies"},
			},
		},
	)
	budget := selectedBudget()
	summary := complexityqa.Aggregate(budget, complexityqa.Budgeted(budget, declarations), 0, 0)
	return json.Marshal(checkreport.New(summary, true, files))
}

// The document-editing helpers below address one member of a marshaled report
// by a path of object keys and array indexes, so a fixture stays a real
// generated report apart from the one member under test.

func withoutMember(t testing.TB, data string, path ...any) string {
	t.Helper()
	document := unmarshalFixture(t, data)
	parent := descend(t, document, path)
	key := path[len(path)-1].(string)
	if _, ok := parent[key]; !ok {
		t.Fatalf("fixture has no member %q", key)
	}
	delete(parent, key)
	return remarshalFixture(t, document)
}

func withMember(t *testing.T, data string, value any, path ...any) string {
	t.Helper()
	document := unmarshalFixture(t, data)
	descend(t, document, path)[path[len(path)-1].(string)] = value
	return remarshalFixture(t, document)
}

func upperMember(t *testing.T, data string, path ...any) string {
	t.Helper()
	document := unmarshalFixture(t, data)
	parent := descend(t, document, path)
	key := path[len(path)-1].(string)
	value := parent[key]
	delete(parent, key)
	parent[strings.ToUpper(key[:1])+key[1:]] = value
	return remarshalFixture(t, document)
}

func unmarshalFixture(t testing.TB, data string) any {
	t.Helper()
	var document any
	if err := json.Unmarshal([]byte(data), &document); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	return document
}

func descend(t testing.TB, document any, path []any) map[string]any {
	t.Helper()
	for _, step := range path[:len(path)-1] {
		switch node := step.(type) {
		case string:
			next, ok := document.(map[string]any)[node]
			if !ok {
				t.Fatalf("fixture has no member %q", node)
			}
			document = next
		case int:
			items, ok := document.([]any)
			if !ok || node >= len(items) {
				t.Fatalf("fixture has no element %d", node)
			}
			document = items[node]
		default:
			t.Fatalf("bad path step %v", step)
		}
	}
	parent, ok := document.(map[string]any)
	if !ok {
		t.Fatalf("fixture member %v is not an object", path[len(path)-1])
	}
	return parent
}

func remarshalFixture(t testing.TB, document any) string {
	t.Helper()
	out, err := json.Marshal(document)
	if err != nil {
		t.Fatalf("fixture: %v", err)
	}
	return string(out)
}
