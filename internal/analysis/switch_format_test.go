package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// formattedAssumption is the precondition the formatted fallback carries about the one
// operation of the import it calls. It is restated here rather than shared with the
// rules, so a change to the wording fails a test.
const formattedAssumption = "fmt was not loaded, so the model assumes standard fmt.Sprintf behavior " +
	"and constant work for this fixed format and one machine integer"

// intShadowAssumption is the second precondition, about the conversion's own spelling.
const intShadowAssumption = "the predeclared int is not shadowed by a declaration this analysis cannot read"

// refusedSwitchReason is what a declaration the switch rule declines reports: the
// ordinary branching reason, not a bound the formatted rule should have earned.
const refusedSwitchReason = "branching constructs are not supported"

// formatted wraps declarations in the reference file: one named integer type, one of
// its constants and one import of fmt, so a fixture holds only the shape the case is
// about. Every fixture names the package through that import, so no import is unused.
func formatted(declarations ...string) string {
	return "package demo\n\nimport \"fmt\"\n\ntype Phase int\n\nconst On Phase = 1\n\n" +
		strings.Join(declarations, "\n\n") + "\n"
}

// qualified replaces the package qualifier of a declaration, so one fixture can be
// read through an alias or through another package without restating the whole shape.
func qualified(declaration, qualifier string) string {
	return strings.Replace(declaration, "fmt.Sprintf(", qualifier+".Sprintf(", 1)
}

// packageLabel is the accepted shape as one package-mode file, shared by the
// package-mode cases.
var packageLabel = packageInput("label.go", `import "fmt"

type Phase int

const On Phase = 1

func (p Phase) String() string {
	switch p {
	case On:
		return "on"
	default:
		return fmt.Sprintf("phase(%d)", int(p))
	}
}`)

// TestFormattedSwitchFallbackIsOneConditionalConstant covers the accepted shape in both
// fallback forms, with either input form, and with the verb reached through an escape.
func TestFormattedSwitchFallbackIsOneConditionalConstant(t *testing.T) {
	tests := []struct {
		name        string
		callee      string
		declaration string
	}{
		{"value receiver, default clause", "String",
			`func (p Phase) String() string { switch p { case On: return "on"; default: return fmt.Sprintf("phase(%d)", int(p)) } }`},
		{"value receiver, trailing return", "String",
			`func (p Phase) String() string { switch p { case On: return "on" }; return fmt.Sprintf("phase(%d)", int(p)) }`},
		{"integer parameter", "Label",
			`func Label(p Phase) string { switch p { case On: return "on" }; return fmt.Sprintf("phase(%d)", int(p)) }`},
		{"verb reached through an escape", "Label",
			`func Label(p Phase) string { switch p { case On: return "on" }; return fmt.Sprintf("phase(\x25d)", int(p)) }`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := formatted(tt.declaration)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			declaration := declarationOf(t, report, tt.callee)
			if got := describeBound(declaration); got != conditionalBound {
				t.Fatalf("bound = %s, want %s\n  reason: %s", got, conditionalBound, declaration.Reason)
			}
			if declaration.Time.Certainty != analysis.CertaintyConditional {
				t.Errorf("certainty = %v, want conditional", declaration.Time.Certainty)
			}
			if len(declaration.Time.Assumptions) != 2 {
				t.Errorf("assumptions = %q, want the two stated preconditions", declaration.Time.Assumptions)
			}
			if carriesAForeignFact(declaration) {
				t.Error("the declaration carries a measure the rule does not prove")
			}
			// The bound is the declaration's. Viewed on its own, none of the three
			// parts the fallback is made of earns anything.
			for _, part := range []struct {
				kind   analysis.TargetKind
				anchor string
			}{
				{analysis.TargetStatement, "switch p {"},
				{analysis.TargetStatement, "return fmt.Sprintf("},
				{analysis.TargetExpression, "fmt.Sprintf("},
			} {
				if result := wantResult(t, report, src, part.kind, part.anchor); result.Time.Supported() {
					t.Errorf("%s at %q is supported: %s\n  reason: %s",
						part.kind, part.anchor, describeBound(result), result.Reason)
				}
			}
			if !report.ModeledOperation {
				t.Error("the report does not say an imported call earned a conditional bound")
			}
			if !hasLimitation(report, "modeled operations contribute to conditional bounds") {
				t.Errorf("the report does not narrow the import limitation: %v", report.Limitations)
			}
		})
	}
}

// TestFormattedSwitchEvidenceAndAssumptions covers what the proof says it rests on.
func TestFormattedSwitchEvidenceAndAssumptions(t *testing.T) {
	const src = `package demo

import "fmt"

// Phase is one stage of a run.
type Phase int

// On is the first stage.
const On Phase = 1

// String labels one phase.
func (p Phase) String() string {
	switch p {
	case On:
		return "on"
	default:
		return fmt.Sprintf("phase(%d)", int(p))
	}
}
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	declaration := declarationOf(t, report, "String")
	if got := describeBound(declaration); got != conditionalBound {
		t.Fatalf("bound = %s, want %s\n  reason: %s", got, conditionalBound, declaration.Reason)
	}
	for _, claim := range []string{
		"the source bounds the number of case tests of the switch on the integer input p",
		"every ordinary clause returns one string literal directly",
		"one source-fixed format literal holding exactly one %d verb",
		"the format's fixed text plus the decimal digits and at most one minus sign of one machine integer",
		"the output has a bounded length",
		"the plain predeclared int conversion of p itself",
		"never consults a user-defined Formatter, String or Error method",
		"returning the formatted string copies only its fixed-size descriptor",
	} {
		if !contains(declaration.Time.Evidence, claim) {
			t.Errorf("the evidence does not state %q: %q", claim, declaration.Time.Evidence)
		}
	}
	proof := strings.Join(declaration.Time.Evidence, " ")
	if strings.Contains(proof, "every path returns") {
		t.Errorf("the evidence claims a literal-only proof for a formatted fallback: %q", proof)
	}
	if strings.Contains(proof, "storage") {
		t.Errorf("the evidence reaches storage: %q", proof)
	}
	want := []string{formattedAssumption, intShadowAssumption}
	if len(declaration.Time.Assumptions) != len(want) {
		t.Fatalf("assumptions = %q, want %q", declaration.Time.Assumptions, want)
	}
	for i := range want {
		if declaration.Time.Assumptions[i] != want[i] {
			t.Errorf("assumption %d = %q, want %q", i, declaration.Time.Assumptions[i], want[i])
		}
	}
	if !strings.Contains(declaration.Reason, "String selects a string literal from a fixed list of integer cases") {
		t.Errorf("reason %q does not state the fixed case list", declaration.Reason)
	}
}

// TestFormattedSwitchImportBinding covers how the qualifier must bind.
func TestFormattedSwitchImportBinding(t *testing.T) {
	label := `func Label(p Phase) string { switch p { case On: return "on"; default: return fmt.Sprintf("phase(%d)", int(p)) } }`
	t.Run("imported alias", func(t *testing.T) {
		src := strings.Replace(formatted(qualified(label, "f")), `import "fmt"`, `import f "fmt"`, 1)
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("invalid fixture: %v", report.TypeErrors)
		}
		declaration := declarationOf(t, report, "Label")
		if got := describeBound(declaration); got != conditionalBound {
			t.Fatalf("bound = %s, want %s\n  reason: %s", got, conditionalBound, declaration.Reason)
		}
		if !report.ModeledOperation {
			t.Error("the report does not say an imported call earned a conditional bound")
		}
	})
	t.Run("unrelated imports beside fmt", func(t *testing.T) {
		src := `package demo

import (
	"fmt"
	"strings"
)

type Phase int

const On Phase = 1

func (p Phase) String() string {
	switch p {
	case On:
		return "on"
	default:
		return fmt.Sprintf("phase(%d)", int(p))
	}
}

func Normalize(s string) string { return strings.ToLower(s) }
`
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("invalid fixture: %v", report.TypeErrors)
		}
		declaration := declarationOf(t, report, "String")
		if got := describeBound(declaration); got != conditionalBound {
			t.Fatalf("bound = %s, want %s\n  reason: %s", got, conditionalBound, declaration.Reason)
		}
		if !report.ModeledOperation {
			t.Error("the report does not say an imported call earned a conditional bound")
		}
		listed := strings.Join(report.Limitations, "\n")
		for _, path := range []string{"fmt", "strings"} {
			if !strings.Contains(listed, path) {
				t.Errorf("the limitation does not name %s: %v", path, report.Limitations)
			}
		}
	})
	t.Run("siblings in package mode", func(t *testing.T) {
		files, set := syntax.DiscoverTogether([]source.Snapshot{
			packageLabel,
			packageInput("other.go", `import "fmt"

func Banner(n int) string { return fmt.Sprintf("n=%d", n) }`),
		})
		reports := packageReports(t, files, set)
		declaration := declarationOf(t, reports[0], "String")
		if got := describeBound(declaration); got != conditionalBound {
			t.Fatalf("bound = %s, want %s\n  reason: %s", got, conditionalBound, declaration.Reason)
		}
		if len(declaration.Time.Assumptions) != 2 {
			t.Errorf("assumptions = %q, want the two stated preconditions", declaration.Time.Assumptions)
		}
		if !reports[0].ModeledOperation {
			t.Error("the formatted file does not report an imported call")
		}
		if reports[1].ModeledOperation {
			t.Error("the sibling file reports an imported call it never proved")
		}
		if !hasLimitation(reports[0], "modeled operations contribute to conditional bounds") {
			t.Errorf("the formatted report does not narrow the import limitation: %v", reports[0].Limitations)
		}
	})
}

// TestFormattedSwitchRefusesASiblingThatReplacesInt covers the int assumption across
// files in one package. A sibling file may replace the predeclared int for the whole
// selection, and the checker's own object then refuses the conversion, so the
// declaration stays unknown even though this file alone holds the accepted shape.
func TestFormattedSwitchRefusesASiblingThatReplacesInt(t *testing.T) {
	files, set := syntax.DiscoverTogether([]source.Snapshot{
		packageLabel,
		packageInput("int.go", "type int = int32"),
	})
	reports := packageReports(t, files, set)
	declaration := declarationOf(t, reports[0], "String")
	if declaration.Time.Supported() {
		t.Errorf("bound = %s, want unknown\n  reason: %s", describeBound(declaration), declaration.Reason)
	}
	if len(declaration.Time.Assumptions) != 0 {
		t.Errorf("an unknown declaration lists assumptions: %q", declaration.Time.Assumptions)
	}
	if !strings.Contains(declaration.Reason, refusedSwitchReason) {
		t.Errorf("reason %q does not contain %q", declaration.Reason, refusedSwitchReason)
	}
	if reports[0].ModeledOperation {
		t.Error("the report says an imported call earned a conditional bound for a replaced int")
	}
	if !hasLimitation(reports[0], "imports were not loaded") {
		t.Errorf("the report does not keep the import visible: %v", reports[0].Limitations)
	}
}

// TestFormattedSwitchRefusesShapesOutsideTheRule covers what the rule refuses.
func TestFormattedSwitchRefusesShapesOutsideTheRule(t *testing.T) {
	tests := []struct {
		name        string
		more        string
		declaration string
		reason      string
	}{
		{name: "computed format", more: `var label = "phase(%d)"`,
			declaration: `func Label(p Phase) string { switch p { case On: return "on"; default: return fmt.Sprintf(label, int(p)) } }`},
		{name: "concatenated format", more: `const suffix = ")"`,
			declaration: `func Label(p Phase) string { switch p { case On: return "on"; default: return fmt.Sprintf("phase(%d)"+suffix, int(p)) } }`},
		{name: "verb other than d",
			declaration: `func Label(p Phase) string { switch p { case On: return "on"; default: return fmt.Sprintf("phase(%v)", int(p)) } }`},
		{name: "second verb",
			declaration: `func Label(p Phase) string { switch p { case On: return "on"; default: return fmt.Sprintf("phase(%d) %d", int(p)) } }`},
		{name: "doubled percent character",
			declaration: `func Label(p Phase) string { switch p { case On: return "on"; default: return fmt.Sprintf("phase(%%d)", int(p)) } }`},
		{name: "width in the verb",
			declaration: `func Label(p Phase) string { switch p { case On: return "on"; default: return fmt.Sprintf("phase(%3d)", int(p)) } }`},
		{name: "flag in the verb",
			declaration: `func Label(p Phase) string { switch p { case On: return "on"; default: return fmt.Sprintf("phase(%-d)", int(p)) } }`},
		{name: "different argument", more: `var other Phase`,
			declaration: `func Label(p Phase) string { switch p { case On: return "on"; default: return fmt.Sprintf("phase(%d)", int(other)) } }`},
		{name: "the tag itself, not a conversion",
			declaration: `func Label(p Phase) string { switch p { case On: return "on"; default: return fmt.Sprintf("phase(%d)", p) } }`},
		{name: "conversion to another integer type",
			declaration: `func Label(p Phase) string { switch p { case On: return "on"; default: return fmt.Sprintf("phase(%d)", int64(p)) } }`},
		{name: "shadowed predeclared int", more: `type int = int32`,
			declaration: `func Label(p Phase) string { switch p { case On: return "on"; default: return fmt.Sprintf("phase(%d)", int(p)) } }`},
		{name: "the qualifier shadowed by a parameter", more: `func (p Phase) Sprintf(format string, v int) string { return format }`,
			declaration: `func Label(fmt Phase) string { switch fmt { case On: return "on"; default: return fmt.Sprintf("phase(%d)", int(fmt)) } }`},
		{name: "unqualified lookalike",
			more: "func Banner(n int) string { return fmt.Sprintf(\"n=%d\", n) }\n\n" +
				`func Sprintf(format string, value int) string { return format }`,
			declaration: `func Label(p Phase) string { switch p { case On: return "on"; default: return Sprintf("phase(%d)", int(p)) } }`},
		{name: "operand reached through a method", more: `func (p Phase) Code() int { return int(p) }`,
			declaration: `func Label(p Phase) string { switch p { case On: return "on"; default: return fmt.Sprintf("phase(%d)", int(p.Code())) } }`},
		{name: "no value argument",
			declaration: `func Label(p Phase) string { switch p { case On: return "on"; default: return fmt.Sprintf("phase(%d)") } }`},
		{name: "extra value argument",
			declaration: `func Label(p Phase) string { switch p { case On: return "on"; default: return fmt.Sprintf("phase(%d)", int(p), 2) } }`},
		{name: "spread operands", more: `var extra []any`,
			declaration: `func Label(p Phase) string { switch p { case On: return "on"; default: return fmt.Sprintf("phase(%d)", int(p), extra...) } }`},
		{name: "type error in the value argument",
			declaration: `func Label(p Phase) string { switch p { case On: return "on"; default: return fmt.Sprintf("phase(%d)", int(p)+"x") } }`},
		{name: "formatting in an ordinary clause",
			declaration: `func Label(p Phase) string { switch p { case On: return fmt.Sprintf("phase(%d)", int(p)); default: return "off" } }`},
		{name: "no ordinary case",
			declaration: `func Label(p Phase) string { switch p { default: return fmt.Sprintf("phase(%d)", int(p)) } }`},
		{name: "default clause and a trailing format",
			declaration: `func Label(p Phase) string { switch p { case On: return "on"; default: return "off" }; return fmt.Sprintf("phase(%d)", int(p)) }`},
		{name: "switch with an initializer",
			declaration: `func Label(p Phase) string { switch _ = p; p { case On: return "on"; default: return fmt.Sprintf("phase(%d)", int(p)) } }`},
		{name: "generic declaration", reason: "is generic",
			declaration: `func Label[T any](p Phase) string { switch p { case On: return "on"; default: return fmt.Sprintf("phase(%d)", int(p)) } }`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			declarations := []string{tt.declaration}
			if tt.more != "" {
				declarations = []string{tt.more, tt.declaration}
			}
			report, _ := analyzeSource(t, formatted(declarations...))
			declaration := declarationOf(t, report, "Label")
			if declaration.Time.Supported() {
				t.Errorf("claimed as %s, want unknown\n  reason: %s", describeBound(declaration), declaration.Reason)
			}
			if len(declaration.Time.Assumptions) != 0 {
				t.Errorf("an unknown declaration lists assumptions: %q", declaration.Time.Assumptions)
			}
			reason := tt.reason
			if reason == "" {
				reason = refusedSwitchReason
			}
			if !strings.Contains(declaration.Reason, reason) {
				t.Errorf("reason %q does not contain %q", declaration.Reason, reason)
			}
			if report.ModeledOperation {
				t.Error("the report says an imported call earned a conditional bound for a refused shape")
			}
			if !hasLimitation(report, "imports were not loaded") {
				t.Errorf("the report does not keep the import visible: %v", report.Limitations)
			}
			if strings.Contains(strings.Join(report.Limitations, "\n"), "modeled operations contribute to conditional bounds") {
				t.Errorf("the limitation claims an exception for a refused shape: %v", report.Limitations)
			}
		})
	}
}

// TestFormattedSwitchRefusesImportFormsOutsideTheRule covers the import forms the
// rule refuses.
func TestFormattedSwitchRefusesImportFormsOutsideTheRule(t *testing.T) {
	label := `func Label(p Phase) string { switch p { case On: return "on"; default: return fmt.Sprintf("phase(%d)", int(p)) } }`
	banner := `func Banner(n int) string { return fmt.Sprintf("n=%d", n) }`
	// file wraps an import block and declarations in the one file shape the rule
	// sees, so each fixture holds only its import forms.
	file := func(specs []string, declarations string) string {
		return "package demo\n\nimport (\n\t" + strings.Join(specs, "\n\t") +
			"\n)\n\ntype Phase int\n\nconst On Phase = 1\n\n" + declarations + "\n"
	}
	tests := []struct {
		name string
		src  string
	}{
		{
			name: "dot import beside a usable alias",
			src:  file([]string{`. "fmt"`, `f "fmt"`}, qualified(label, "f")),
		},
		{
			name: "blank import beside a usable alias",
			src:  file([]string{`_ "fmt"`, `f "fmt"`}, qualified(label, "f")),
		},
		{
			name: "duplicate fmt import",
			src:  file([]string{`"fmt"`, `"fmt"`}, label),
		},
		{
			name: "a package of another path",
			src:  file([]string{`"fmt"`, `s "strings"`}, banner+"\n\n"+qualified(label, "s")),
		},
		{
			name: "an alias bound to the fmt qualifier",
			src:  file([]string{`"fmt"`, `fmt "strings"`}, label),
		},
		{
			name: "the alias before the fmt import",
			src:  file([]string{`fmt "strings"`, `"fmt"`}, label),
		},
		{
			name: "one alias for two paths",
			src:  file([]string{`f "fmt"`, `f "strings"`}, qualified(label, "f")),
		},
		{
			name: "the same implicit qualifier",
			src:  file([]string{`"fmt"`, `"example.org/fmt"`}, label),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			declaration := declarationOf(t, report, "Label")
			if declaration.Time.Supported() {
				t.Errorf("claimed as %s, want unknown\n  reason: %s", describeBound(declaration), declaration.Reason)
			}
			if report.ModeledOperation {
				t.Error("the report says an imported call earned a conditional bound for a refused import")
			}
			if !hasLimitation(report, "imports were not loaded") {
				t.Errorf("the report does not keep the import visible: %v", report.Limitations)
			}
			if strings.Contains(strings.Join(report.Limitations, "\n"), "modeled operations contribute to conditional bounds") {
				t.Errorf("the limitation claims an exception for a refused import: %v", report.Limitations)
			}
		})
	}
}
