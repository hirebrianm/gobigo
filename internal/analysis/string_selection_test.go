package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// stringSelectionFixture is the canonical first-match string selection, with
// each case's substitutions applied in order.
func stringSelectionFixture(options ...nestedFixtureOption) string {
	src := `package demo

func Choose(parts []string) string {
    for _, part := range parts {
        if part != "" {
            return part
        }
    }
    return ""
}
`
	for _, option := range options {
		src = option(src)
	}
	return src
}

// stringSelectionSkipGuard rewrites the direct guard to its skip equivalent:
// the if skips the unwanted elements with a bare continue on operator, and the
// return of the element follows the if.
func stringSelectionSkipGuard(operator string) nestedFixtureOption {
	return replace("        if part != \"\" {\n            return part\n        }",
		"        if part "+operator+" \"\" {\n            continue\n        }\n        return part")
}

// checkStringSelection asserts the established pair of one well-typed
// selection: the declaration stays unknown beside it, the pair carries the
// exact size, growth and expressions, the evidence names the fixed literal,
// the descriptor copy, the early, last and absent matches and the empty or
// nil slice, and nothing else in the file carries the cases.
func checkStringSelection(t *testing.T, src string, size analysis.Dimension) {
	t.Helper()
	report, _ := analyzeSource(t, src)
	result := resultAt(t, report, src, "func ")
	pair := result.Cases()
	if report.IllTyped || pair == nil || pair != result.Search || result.Time.Supported() ||
		pair.Strategy != analysis.SearchRange || pair.Certainty != analysis.CertaintyEstablished ||
		len(pair.Assumptions) != 0 || strings.Contains(result.Reason, "Θ") {
		t.Fatalf("unexpected result:\n%s", dumpResults(report))
	}
	if !strings.Contains(result.Reason, "no single tight bound") {
		t.Errorf("the declaration reason does not state the two-case boundary: %s", result.Reason)
	}
	if pair.Size != size || pair.Best.Expression != "1" || pair.Best.Growth != analysis.GrowthConstant ||
		pair.Worst.Expression != "1 + "+size.Symbol || pair.Worst.Growth != analysis.GrowthLinear {
		t.Errorf("unexpected cases: %+v", pair)
	}
	best := strings.Join(pair.Best.Evidence, " ")
	worst := strings.Join(pair.Worst.Evidence, " ")
	for _, phrase := range []string{"empty or nil slice", "fixed-size literal", "string descriptor"} {
		if !strings.Contains(best, phrase) {
			t.Errorf("the best evidence never states %q", phrase)
		}
	}
	for _, phrase := range []string{"1 to " + size.Symbol, "early match", "last position", "no match",
		"empty or nil slice", "fixed-size literal", "string descriptor"} {
		if !strings.Contains(worst, phrase) {
			t.Errorf("the worst evidence never states %q", phrase)
		}
	}
	if strings.Contains(best+worst, "key") || strings.Contains(best+worst, "len(") {
		t.Errorf("the evidence carries integer-key or len wording: %s %s", best, worst)
	}
	for _, child := range report.Results {
		if child.Target != result.Target && child.Search != nil {
			t.Errorf("cases leaked to %s", child.Kind)
		}
	}
}

// TestStringSelectionCases covers both parameter spellings, both operand
// orders, the two skip forms and different comparison and fallback literals.
func TestStringSelectionCases(t *testing.T) {
	size := analysis.Dimension{Name: "parts", Symbol: "n", Definition: "n = len(parts)"}
	for _, testCase := range []struct {
		name    string
		options []nestedFixtureOption
	}{
		{"slice", nil},
		{"variadic", []nestedFixtureOption{replace("parts []string", "parts ...string")}},
		{"reversed", []nestedFixtureOption{replace("part != \"\"", "\"\" != part")}},
		{"variadic reversed", []nestedFixtureOption{
			replace("parts []string", "parts ...string"),
			replace("part != \"\"", "\"\" != part"),
		}},
		{"equality", []nestedFixtureOption{replace("part != \"\"", "part == \"\"")}},
		{"equality skip", []nestedFixtureOption{stringSelectionSkipGuard("==")}},
		{"inequality skip", []nestedFixtureOption{stringSelectionSkipGuard("!=")}},
		{"variadic equality skip", []nestedFixtureOption{
			replace("parts []string", "parts ...string"),
			stringSelectionSkipGuard("=="),
		}},
		{"different literals", []nestedFixtureOption{
			replace("part != \"\"", "part != \"x\""),
			replace("    return \"\"", "    return \"-\""),
		}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			checkStringSelection(t, stringSelectionFixture(testCase.options...), size)
		})
	}
	t.Run("collision names", func(t *testing.T) {
		collisions := strings.NewReplacer(
			"parts []string", "n []string",
			"for _, part := range parts", "for _, N := range n",
			"part != \"\"", "N != \"\"",
			"return part", "return N",
		).Replace(stringSelectionFixture())
		checkStringSelection(t, collisions, analysis.Dimension{Name: "n", Symbol: "m", Definition: "m = len(n)"})
	})
	t.Run("a parameter and element that take n and m", func(t *testing.T) {
		collisions := strings.NewReplacer(
			"parts []string", "n []string",
			"for _, part := range parts", "for _, m := range n",
			"part != \"\"", "m != \"\"",
			"return part", "return m",
		).Replace(stringSelectionFixture())
		checkStringSelection(t, collisions, analysis.Dimension{Name: "n", Symbol: "N", Definition: "N = len(n)"})
	})
	t.Run("an element named n", func(t *testing.T) {
		collisions := strings.NewReplacer(
			"for _, part := range parts", "for _, n := range parts",
			"part != \"\"", "n != \"\"",
			"return part", "return n",
		).Replace(stringSelectionFixture())
		checkStringSelection(t, collisions, analysis.Dimension{Name: "parts", Symbol: "m", Definition: "m = len(parts)"})
	})
	t.Run("a shadowed len", func(t *testing.T) {
		// The range never reads the built-in len, so a package-level
		// declaration of the same name leaves the established cases alone.
		// It trails the selection, which stays the first anchor.
		shadowed := stringSelectionFixture() + "\nfunc len(parts []string) int { return 0 }\n"
		checkStringSelection(t, shadowed, size)
	})
}

// TestStringSelectionGate forges the shared record gate against the pair one
// selection states. Every corruption must fail Valid.
func TestStringSelectionGate(t *testing.T) {
	checkSearchCasesGate(t, stringSelectionFixture())
}

// checkSearchCasesGate forges the shared record gate against the pair the
// anchor declaration states. Every corruption must fail Valid.
func checkSearchCasesGate(t *testing.T, src string) {
	t.Helper()
	report, _ := analyzeSource(t, src)
	pair := resultAt(t, report, src, "func ").Cases()
	if pair == nil {
		t.Fatalf("missing cases:\n%s", dumpResults(report))
	}
	corruptions := map[string]func(*analysis.SearchCases){
		"conditional": func(f *analysis.SearchCases) {
			f.Certainty = analysis.CertaintyConditional
			f.Assumptions = []string{scanLenPrecondition}
		},
		"assumption":       func(f *analysis.SearchCases) { f.Assumptions = []string{scanLenPrecondition} },
		"strategy scan":    func(f *analysis.SearchCases) { f.Strategy = analysis.SearchScan },
		"strategy bisect":  func(f *analysis.SearchCases) { f.Strategy = analysis.SearchBisect },
		"strategy byte":    func(f *analysis.SearchCases) { f.Strategy = analysis.SearchByteRange },
		"unknown strategy": func(f *analysis.SearchCases) { f.Strategy = analysis.SearchStrategy(99) },
		"worst":            func(f *analysis.SearchCases) { f.Worst.Growth = analysis.GrowthLogarithmic },
		"best":             func(f *analysis.SearchCases) { f.Best.Expression = "1 + n" },
		"extra unit":       func(f *analysis.SearchCases) { f.Size.Definition += " in bytes" },
		"mismatched input": func(f *analysis.SearchCases) { f.Size.Name = "bad" },
		"equal":            func(f *analysis.SearchCases) { f.Worst.Expression = f.Best.Expression },
		"another scope":    func(f *analysis.SearchCases) { f.Scope = "per execution" },
		"no evidence":      func(f *analysis.SearchCases) { f.Worst.Evidence = nil },
	}
	for name, change := range corruptions {
		forged := *pair
		change(&forged)
		if forged.Valid() {
			t.Errorf("accepted forged %s", name)
		}
	}
}

// TestStringSelectionRefusesNearMisses covers the well-typed shapes the rule
// turns away: another slice, a non-blank index, shadowing, runtime and indexed
// comparands, two runtime strings, the misplaced and labeled control forms,
// extra work, and every declaration and type form outside the shape.
func TestStringSelectionRefusesNearMisses(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		options []nestedFixtureOption
	}{
		{"another slice", []nestedFixtureOption{
			replace("package demo", "package demo\nvar others []string"),
			replace("range parts", "range others"),
		}},
		{"a named index", []nestedFixtureOption{
			replace("for _, part := range parts", "for i, part := range parts"),
			replace("        if part != \"\" {", "        _ = i\n        if part != \"\" {"),
		}},
		{"a single variable", []nestedFixtureOption{
			replace("for _, part := range parts {", "for part := range parts {"),
			replace("part != \"\"", "part >= 0"),
			replace("return part", "return \"\""),
		}},
		{"an element shadowing a parameter", []nestedFixtureOption{
			replace("for _, part := range parts", "for _, parts := range parts"),
			replace("part != \"\"", "parts != \"\""),
			replace("return part", "return parts"),
		}},
		{"an element compared with itself", []nestedFixtureOption{
			replace("part != \"\"", "part != part"),
		}},
		{"a runtime comparand", []nestedFixtureOption{
			replace("package demo", "package demo\nvar empty string"),
			replace("part != \"\"", "part != empty"),
		}},
		{"a call comparand", []nestedFixtureOption{
			replace("package demo", "package demo\nfunc trim(text string) string { return text }"),
			replace("part != \"\"", "trim(part) != \"\""),
		}},
		{"a len comparand", []nestedFixtureOption{
			replace("part != \"\"", "len(part) != 0"),
		}},
		{"two runtime strings", []nestedFixtureOption{
			replace("func Choose(parts []string) string {", "func Choose(parts []string, others []string) string {"),
			replace("        if part != \"\" {\n            return part\n        }",
				"        for _, other := range others {\n            if part != other {\n                return part\n            }\n        }"),
		}},
		{"an indexed guard operand", []nestedFixtureOption{
			replace("part != \"\"", "parts[0] != \"\""),
		}},
		{"an indexed match return", []nestedFixtureOption{
			replace("return part", "return parts[0]"),
		}},
		{"a conversion on the match return", []nestedFixtureOption{
			replace("return part", "return string(part)"),
		}},
		{"a literal instead of the element", []nestedFixtureOption{
			replace("return part", "return \"\""),
		}},
		{"a variable fallback", []nestedFixtureOption{
			replace("package demo", "package demo\nvar fallback string"),
			replace("    return \"\"", "    return fallback"),
		}},
		{"a mutation in the loop", []nestedFixtureOption{
			replace("        if part != \"\" {", "        part = \"x\"\n        if part != \"\" {"),
		}},
		{"a labeled continue", []nestedFixtureOption{
			replace("    for _, part := range parts {", "    scan:\n    for _, part := range parts {"),
			stringSelectionSkipGuard("=="),
			replace("            continue", "            continue scan"),
		}},
		{"a misplaced continue", []nestedFixtureOption{
			replace("        }", "        }\n        continue"),
		}},
		{"an extra statement in the guard", []nestedFixtureOption{
			stringSelectionSkipGuard("=="),
			replace("            continue", "            continue\n            _ = part"),
		}},
		{"an if initializer", []nestedFixtureOption{
			replace("if part != \"\" {", "if found := part; found != \"\" {"),
		}},
		{"an else branch", []nestedFixtureOption{
			replace("        }", "        } else {\n            _ = part\n        }"),
		}},
		{"a nested condition", []nestedFixtureOption{
			replace("            return part", "            if part == \"\" {\n                return \"\"\n            }\n            return part"),
		}},
		{"an extra body statement", []nestedFixtureOption{
			replace("    for _, part := range parts {", "    _ = parts\n    for _, part := range parts {"),
		}},
		{"a named result", []nestedFixtureOption{
			replace(") string {", ") (out string) {"),
		}},
		{"an int result", []nestedFixtureOption{
			replace(") string {", ") int {"),
			replace("return part", "return 0"),
			replace("    return \"\"", "    return 1"),
		}},
		{"a second parameter", []nestedFixtureOption{
			replace("parts []string", "parts []string, limit int"),
		}},
		{"a method", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype demo struct{}"),
			replace("func Choose(", "func (box demo) Choose("),
		}},
		{"a generic declaration", []nestedFixtureOption{
			replace("func Choose(", "func Choose[T any]("),
		}},
		{"an array parameter", []nestedFixtureOption{
			replace("parts []string", "parts [4]string"),
		}},
		{"a named slice type", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype words []string"),
			replace("parts []string", "parts words"),
		}},
		{"a named element type", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype name string"),
			replace("parts []string", "parts []name"),
			replace(") string {", ") name {"),
		}},
		{"a shadowed string type", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype string = int"),
			replace("part != \"\"", "part != 0"),
			replace("    return \"\"", "    return 0"),
		}},
		{"an aliased element type", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype text = string"),
			replace("parts []string", "parts []text"),
		}},
		{"an aliased slice type", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype texts = []string"),
			replace("parts []string", "parts texts"),
		}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			checkNoSearch(t, stringSelectionFixture(testCase.options...))
		})
	}
}

// TestStringSelectionRefusesIllTyped covers the fixtures that do not type
// check: the checker, not the rule, finds them first, and nothing states cases.
func TestStringSelectionRefusesIllTyped(t *testing.T) {
	for _, src := range []string{
		strings.Replace(stringSelectionFixture(), "part != \"\"", "part != 0", 1),
		strings.Replace(stringSelectionFixture(), "parts []string", "parts ...[]string", 1),
		strings.Replace(stringSelectionFixture(), ") string {", ") (string, string) {", 1),
		strings.Replace(stringSelectionFixture(), "for _, part := range parts", "for i, part := range parts", 1),
		stringSelectionFixture(
			replace("package demo", "package demo\n\ntype name string"),
			replace("parts []string", "parts []name"),
		),
		stringSelectionFixture(
			replace("package demo", "package demo\n\ntype myText string\n\ntype string = myText"),
		),
	} {
		report, _ := analyzeSource(t, src)
		if !report.IllTyped {
			t.Fatalf("the fixture was expected not to type check:\n%v", report.TypeErrors)
		}
		for _, result := range report.Results {
			if result.Search != nil {
				t.Errorf("the ill typed declaration states cases:\n%s", dumpResults(report))
			}
		}
	}
}
