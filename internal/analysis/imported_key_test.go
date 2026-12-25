package analysis_test

import (
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// importedKeyCase is one fixture of the suppression table.
type importedKeyCase struct {
	name     string
	code     string
	illTyped bool
	typeErrs int
	// wantAt, when set, is the physical line the remaining diagnostic names.
	wantAt string
}

// TestImportedMapKeyUnusedSuppression covers the one kind of diagnostic this
// analysis suppresses: the checker's soft unused-variable report for a string
// variable held as the value of a map[string]string literal keyed by an
// exported member of an import this analysis does not load. With no importer
// installed, the import name binds to a placeholder package with an empty
// scope, so the checker cannot resolve the key, skips the literal's value, and
// records no use for the variable. The suppression drops only that report;
// every other diagnostic is kept, the import stays a limitation, and the
// function stays unknown. Each case runs as a single file and as one file of a
// package selection.
func TestImportedMapKeyUnusedSuppression(t *testing.T) {
	for _, tc := range []importedKeyCase{
		{
			name: "positive",
			code: `import "time"

func Record() map[string]string {
	doc := "value"
	return map[string]string{time.RFC3339: doc}
}
`,
		},
		{
			name: "alias",
			code: `import t "time"

func Record() map[string]string {
	doc := "value"
	return map[string]string{t.RFC3339: doc}
}
`,
		},
		{
			// Both declarations are named doc. The inner use is skipped with
			// the invalid key, so the rule drops the inner declaration's
			// report; the outer one, genuinely unused, is kept at its own line.
			name:     "shadowed inner use",
			illTyped: true,
			typeErrs: 1,
			wantAt:   "line 5,",
			code: `import "time"

func Shadowed() map[string]string {
	doc := "outer"
	{
		doc := "inner"
		_ = map[string]string{time.RFC3339: doc}
	}
	return map[string]string{}
}
`,
		},
		{
			// A value the checker cannot resolve to a builtin string keeps
			// its report.
			name:     "wrong type",
			illTyped: true,
			typeErrs: 1,
			code: `import "time"

func Counted() map[string]string {
	count := 1
	return map[string]string{time.RFC3339: count}
}
`,
		},
		{
			// A key that is not a direct exported selector on a package name
			// keeps both the undefined-name report and the value's report.
			name:     "unresolved local key",
			illTyped: true,
			typeErrs: 2,
			code: `import "time"

func Missing() map[string]string {
	doc := "value"
	return map[string]string{missing: doc}
}
`,
		},
		{
			// An independent error in the same file is kept while the false
			// report in the first function is dropped.
			name:     "independent error",
			illTyped: true,
			typeErrs: 1,
			code: `import "time"

func Record() map[string]string {
	doc := "value"
	return map[string]string{time.RFC3339: doc}
}

func Independent() int {
	total := "text" + 1
	return total
}
`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, "package p\n"+tc.code)
			checkImportedKeyReport(t, report, tc)
			files, set := syntax.DiscoverTogether([]source.Snapshot{packageInput("a.go", tc.code)})
			checkImportedKeyReport(t, packageReports(t, files, set)[0], tc)
		})
	}
}

// checkImportedKeyReport asserts the facts every case of the rule must hold:
// the unloaded import stays a limitation, the first function stays unknown, the
// file's ill-typed flag and type-error count are the expected ones, and when
// the case names a line, the remaining diagnostic is the one at that line.
func checkImportedKeyReport(t *testing.T, report analysis.Report, tc importedKeyCase) {
	t.Helper()
	if !hasLimitation(report, "imports were not loaded") {
		t.Errorf("the report does not list the unloaded import: %v", report.Limitations)
	}
	if len(report.Results) == 0 {
		t.Fatal("the report holds no results")
	}
	if report.Results[0].Supported() {
		t.Errorf("the first function does not stay unknown: %+v", report.Results[0])
	}
	if report.IllTyped != tc.illTyped {
		t.Errorf("IllTyped = %v, want %v: %v", report.IllTyped, tc.illTyped, report.TypeErrors)
	}
	if len(report.TypeErrors) != tc.typeErrs {
		t.Errorf("got %d type errors, want %d: %v", len(report.TypeErrors), tc.typeErrs, report.TypeErrors)
	}
	if tc.wantAt != "" && (len(report.TypeErrors) == 0 || !hasPosition(report.TypeErrors[0], tc.wantAt)) {
		t.Errorf("the remaining diagnostic does not name %s: %v", tc.wantAt, report.TypeErrors)
	}
}
