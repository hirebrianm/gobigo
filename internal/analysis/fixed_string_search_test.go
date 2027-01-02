package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// fixedStringSearchFixture is the canonical first-index search of a fixed
// string in a plain []string, with each case's substitutions applied in order.
func fixedStringSearchFixture(options ...nestedFixtureOption) string {
	src := `package demo

const marker = "ok"

func Find(words []string) int {
    for i, word := range words {
        if word == marker {
            return i
        }
    }
    return -1
}
`
	for _, option := range options {
		src = option(src)
	}
	return src
}

// fixedStringSearchSkipGuard rewrites the direct guard to its skip equivalent:
// the if skips the unwanted elements with a bare continue on operator, and the
// return of the index follows the if.
func fixedStringSearchSkipGuard(operator string) nestedFixtureOption {
	return replace("        if word == marker {\n            return i\n        }",
		"        if word "+operator+" marker {\n            continue\n        }\n        return i")
}

// checkFixedStringSearch asserts the established pair of one well-typed search:
// the exact size, growth and expressions, the evidence's fixed text, descriptor,
// attainable matches and empty or nil slice, the fixed-width storage clause with
// no payload copy, and no cases or record on any other target in the file.
func checkFixedStringSearch(t *testing.T, src string, size analysis.Dimension) {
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
	for _, phrase := range []string{"empty or nil slice", "fixed text", "descriptor"} {
		if !strings.Contains(best, phrase) {
			t.Errorf("the best evidence never states %q", phrase)
		}
	}
	for _, phrase := range []string{"1 to " + size.Symbol, "early match", "for every positive size",
		"either input needs all", "in-range index", "a miss returns -1", "empty or nil slice", "fixed text",
		"string descriptor"} {
		if !strings.Contains(worst, phrase) {
			t.Errorf("the worst evidence never states %q", phrase)
		}
	}
	if strings.Contains(best+worst, "len(") {
		t.Errorf("the evidence carries len wording: %s %s", best, worst)
	}
	// The storage record states the fixed-width index and descriptor over the one
	// invocation, and no measure cites a size.
	requireLoopReuseSpace(t, "Find", result.Space, "never duplicates the input backing storage")
	joined := strings.Join(result.Space.Evidence, " ")
	for _, phrase := range []string{"string descriptor", "payload"} {
		if !strings.Contains(joined, phrase) {
			t.Errorf("the space evidence lacks %q: %q", phrase, result.Space.Evidence)
		}
	}
	for _, measure := range [...]analysis.Bound{result.Space.Additional, result.Space.Output} {
		if measure.Dimension.Name != "" || measure.Dimension.Symbol != "" ||
			measure.Dimension.Definition != "" || measure.InnerDimension.Name != "" ||
			measure.InnerDimension.Symbol != "" {
			t.Errorf("a space measure cites a size: %+v", measure)
		}
	}
	for _, child := range report.Results {
		if child.Target != result.Target {
			if child.Search != nil {
				t.Errorf("cases leaked to %s", child.Kind)
			}
			if child.Space != nil {
				t.Errorf("space leaked to %s", child.Kind)
			}
		}
	}
}

// TestFixedStringSearchCases covers the named constant, the literal forms, both
// operand orders, both skip forms, the typed constant and the size symbols kept
// distinct from every name the source states, the constant identifier included.
func TestFixedStringSearchCases(t *testing.T) {
	size := analysis.Dimension{Name: "words", Symbol: "n", Definition: "n = len(words)"}
	for _, testCase := range []struct {
		name    string
		options []nestedFixtureOption
		size    analysis.Dimension
	}{
		{"named constant", nil, size},
		{"literal", []nestedFixtureOption{replace("word == marker", `word == "ok"`)}, size},
		{"raw literal", []nestedFixtureOption{replace("word == marker", "word == `ok`")}, size},
		{"typed constant", []nestedFixtureOption{replace(`const marker = "ok"`, `const marker string = "ok"`)}, size},
		{"reversed", []nestedFixtureOption{replace("word == marker", "marker == word")}, size},
		{"skip", []nestedFixtureOption{fixedStringSearchSkipGuard("!=")}, size},
		{"reversed skip", []nestedFixtureOption{
			fixedStringSearchSkipGuard("!="),
			replace("word != marker", "marker != word"),
		}, size},
		{"a parameter named n", []nestedFixtureOption{
			replace("words []string", "n []string"),
			replace("range words", "range n"),
		}, analysis.Dimension{Name: "n", Symbol: "m", Definition: "m = len(n)"}},
		{"an index named n", []nestedFixtureOption{
			replace("for i, word", "for n, word"),
			replace("return i", "return n"),
		}, analysis.Dimension{Name: "words", Symbol: "m", Definition: "m = len(words)"}},
		{"an element named n", []nestedFixtureOption{
			replace("for i, word", "for i, n"),
			replace("word ==", "n =="),
		}, analysis.Dimension{Name: "words", Symbol: "m", Definition: "m = len(words)"}},
		{"a constant named n", []nestedFixtureOption{
			replace(`const marker = "ok"`, `const n = "ok"`),
			replace("word == marker", "word == n"),
		}, analysis.Dimension{Name: "words", Symbol: "m", Definition: "m = len(words)"}},
		{"a shadowed len", []nestedFixtureOption{
			replace("    return -1\n}", "    return -1\n}\n\nfunc len(words []string) int { return 0 }"),
		}, size},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			checkFixedStringSearch(t, fixedStringSearchFixture(testCase.options...), testCase.size)
		})
	}
}

// TestFixedStringSearchGate forges the shared record gate against the pair one
// search states. Every corruption must fail Valid.
func TestFixedStringSearchGate(t *testing.T) {
	checkSearchCasesGate(t, fixedStringSearchFixture())
}

// TestFixedStringSearchRefusesNearMisses covers the well-typed shapes the rule
// turns away: the variadic spelling, a blank declaration name, blank and
// shadowing range variables, dynamic and computed comparands, the wrong result,
// the inverted guards, the misplaced and labeled control forms, extra work and
// every declaration and type form outside the shape.
func TestFixedStringSearchRefusesNearMisses(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		options []nestedFixtureOption
	}{
		{"variadic", []nestedFixtureOption{replace("words []string", "words ...string")}},
		{"a blank function name", []nestedFixtureOption{replace("func Find(", "func _(")}},
		{"a blank index", []nestedFixtureOption{
			replace("for i, word := range words", "for _, word := range words"),
			replace("return i", "return 0"),
		}},
		{"a blank element", []nestedFixtureOption{
			replace("for i, word := range words", "for i, _ := range words"),
			replace("if word == marker {", "if words[i] == marker {"),
		}},
		{"a named result", []nestedFixtureOption{replace(") int {", ") (found int) {")}},
		{"a bool result", []nestedFixtureOption{
			replace("for i, word := range words", "for _, word := range words"),
			replace(") int {", ") bool {"),
			replace("return i", "return true"),
			replace("    return -1", "    return false"),
		}},
		{"a second parameter", []nestedFixtureOption{
			replace("const marker = \"ok\"\n\n", ""),
			replace("words []string", "words []string, marker string"),
		}},
		{"a runtime variable key", []nestedFixtureOption{replace(`const marker = "ok"`, `var marker = "ok"`)}},
		{"a call comparand", []nestedFixtureOption{
			replace("package demo", "package demo\n\nfunc norm(word string) string { return word }"),
			replace("word == marker", "norm(word) == marker"),
		}},
		{"the element compared with itself", []nestedFixtureOption{replace("word == marker", "word == word")}},
		{"a single-index range with an indexed guard", []nestedFixtureOption{
			replace("for i, word := range words", "for i := range words"),
			replace("if word == marker {", "if words[i] == marker {"),
		}},
		{"an inverted equality", []nestedFixtureOption{replace("word == marker", "word != marker")}},
		{"a skip on equality", []nestedFixtureOption{fixedStringSearchSkipGuard("==")}},
		{"a labeled continue", []nestedFixtureOption{
			replace("    for i, word := range words {", "    scan:\n    for i, word := range words {"),
			fixedStringSearchSkipGuard("!="),
			replace("            continue", "            continue scan"),
		}},
		{"an if initializer", []nestedFixtureOption{replace("if word == marker {", "if found := word; found == marker {")}},
		{"an else branch", []nestedFixtureOption{replace("        }", "        } else {\n            _ = word\n        }")}},
		{"a mutation in the loop", []nestedFixtureOption{replace("        if word ==", "        word = \"x\"\n        if word ==")}},
		{"an extra body statement", []nestedFixtureOption{replace("    for i, word := range words {", "    _ = words\n    for i, word := range words {")}},
		{"a wrong miss", []nestedFixtureOption{replace("return -1", "return 0")}},
		{"a wrong match return", []nestedFixtureOption{replace("return i", "return i + 1")}},
		{"an element shadowing the parameter", []nestedFixtureOption{
			replace("for i, word := range words", "for i, words := range words"),
			replace("if word ==", "if words =="),
		}},
		{"an index shadowing the parameter", []nestedFixtureOption{
			replace("for i, word := range words", "for words, word := range words"),
			replace("return i", "return words"),
		}},
		{"a method", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype demo struct{}"),
			replace("func Find(", "func (box demo) Find("),
		}},
		{"a generic declaration", []nestedFixtureOption{replace("func Find(", "func Find[T any](")}},
		{"an array parameter", []nestedFixtureOption{replace("words []string", "words [4]string")}},
		{"a named slice type", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype strings []string"),
			replace("words []string", "words strings"),
		}},
		{"a named element type", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype name string"),
			replace("words []string", "words []name"),
		}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			checkNoFixedStringSearch(t, fixedStringSearchFixture(testCase.options...))
		})
	}
}

// checkNoFixedStringSearch asserts the refused search — named Find, or _ where a
// case renames it — states neither cases nor a space record, even when another
// declaration in the fixture keeps whatever a different rule proves for it.
func checkNoFixedStringSearch(t *testing.T, src string) {
	t.Helper()
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the fixture does not type check:\n%v", report.TypeErrors)
	}
	name := "Find"
	if strings.Contains(src, "func _(") {
		name = "_"
	}
	result := declarationOf(t, report, name)
	if result.Search != nil || result.Space != nil {
		t.Errorf("the refused shape states cases or space:\n%s", dumpResults(report))
	}
}

// TestFixedStringSearchRefusesBrokenConstants holds the control the shared
// broken-constant index exists for: a search comparing against a constant the
// checker rejected, and one against a constant derived from it, state no cases
// and no storage record, while the healthy neighbor over a clean constant keeps
// the established pair.
//
// Reasoning: a duplicate declaration leaves go/types holding a usable object
// and value for the name, so the recovered value alone cannot show the source
// fixed it. The refusal rests on the broken-constant index its derivations
// close over, and the healthy constant is a different object.
func TestFixedStringSearchRefusesBrokenConstants(t *testing.T) {
	// The three searches differ only in the constant the guard compares.
	search := func(name, key string) string {
		return `func ` + name + `(words []string) int {
    for i, word := range words {
        if word == ` + key + ` {
            return i
        }
    }
    return -1
}

`
	}
	src := `package demo

const marker = "ok"
const marker = "no"
const derived = marker
const clean = "ok"

` + search("Find", "marker") + search("Derived", "derived") + search("Clean", "clean")
	report, _ := analyzeSource(t, src)
	if !report.IllTyped || len(report.TypeErrors) == 0 {
		t.Fatalf("the fixture should be ill typed, but is not: %v", report.TypeErrors)
	}
	for _, name := range []string{"Find", "Derived"} {
		result := declarationOf(t, report, name)
		if result.Search != nil || result.Space != nil {
			t.Errorf("%s states cases or space for a broken constant:\n%s", name, dumpResults(report))
		}
	}
	pair := declarationOf(t, report, "Clean").Cases()
	size := analysis.Dimension{Name: "words", Symbol: "n", Definition: "n = len(words)"}
	if pair == nil || pair.Strategy != analysis.SearchRange ||
		pair.Certainty != analysis.CertaintyEstablished || pair.Size != size {
		t.Errorf("the healthy neighbor lost its pair:\n%s", dumpResults(report))
	}
}
