package analysis_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// continueFixture rewrites a direct match to skip mismatches and then return.
func continueFixture(t *testing.T, canonical, operand, key string) string {
	t.Helper()
	swapped := strings.Replace(canonical, operand+" == "+key, operand+" != "+key, 1)
	if swapped == canonical {
		t.Fatalf("the fixture makes no %s == %s comparison", operand, key)
	}
	guard, rest, ok := strings.Cut(swapped, "\t\t\treturn ")
	if !ok {
		t.Fatalf("the fixture holds no match inside its guard:\n%s", canonical)
	}
	match, closing, ok := strings.Cut(rest, "\n\t\t}\n")
	if !ok {
		t.Fatalf("the fixture holds no closed guard body:\n%s", canonical)
	}
	return guard + "\t\t\tcontinue\n\t\t}\n\t\treturn " + match + "\n" + closing
}

// statedCases requires a valid pair of cases on a well-typed declaration.
func statedCases(t *testing.T, src string) *analysis.SearchCases {
	t.Helper()
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the fixture does not type check:\n%v", report.TypeErrors)
	}
	cases := resultAt(t, report, src, "func ").Cases()
	if cases == nil {
		t.Fatalf("no cases:\n%s", dumpResults(report))
	}
	return cases
}

// Both operand orders must preserve all evidence from the direct search.
func TestSearchAcceptsTheContinueForm(t *testing.T) {
	for _, testCase := range []struct{ name, src, operand, key string }{
		{"indexed int index", scanFixture(), "values[i]", "target"},
		{"indexed int flag", intFlagFixture(), "values[i]", "target"},
		{"indexed byte index", indexedByteSource("int", "i", "-1"), "data[i]", "key"},
		{"indexed byte flag", indexedByteSource("bool", "true", "false"), "data[i]", "key"},
		{"indexed string index", indexedStringSource("int", "i", "-1"), "text[i]", "key"},
		{"indexed string flag", indexedStringSource("bool", "true", "false"), "text[i]", "key"},
		{"range pair", rangeFixture(), "value", "key"},
		{"range pair flag", membershipSource, "value", "key"},
		{"range index", indexedRangeSource, "values[i]", "key"},
		{"range index flag", indexedMembershipSource, "values[i]", "key"},
		{"rune pair", runeFixture(), "current", "key"},
		{"rune flag", strings.Replace(membershipSource, "values []int, key int", "values string, key rune", 1),
			"value", "key"},
		{"byte pair", bytePairSource, "b", "key"},
		{"byte pair flag", byteFlagReplacement.Replace(bytePairSource), "b", "key"},
		{"byte index", byteIndexedReplacement.Replace(bytePairSource), "data[i]", "key"},
		{"byte index flag", byteFlagReplacement.Replace(byteIndexedReplacement.Replace(bytePairSource)),
			"data[i]", "key"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			want := statedCases(t, testCase.src)
			skipped := continueFixture(t, testCase.src, testCase.operand, testCase.key)
			if got := statedCases(t, skipped); !reflect.DeepEqual(got, want) {
				t.Errorf("the continue form states\n%+v\nwant the record the direct match states\n%+v", got, want)
			}
			left := strings.Replace(skipped, testCase.operand+" != "+testCase.key,
				testCase.key+" != "+testCase.operand, 1)
			if left == skipped {
				t.Fatalf("the continue form makes no %s != %s comparison", testCase.operand, testCase.key)
			}
			if got := statedCases(t, left); !reflect.DeepEqual(got, want) {
				t.Errorf("the key on the left states\n%+v\nwant the record the direct match states\n%+v",
					got, want)
			}
		})
	}
}

// Each rejected variant must still parse and type check.
func TestContinueFormRefusesNearMisses(t *testing.T) {
	indexed := continueFixture(t, scanFixture(), "values[i]", "target")
	flag := continueFixture(t, intFlagFixture(), "values[i]", "target")
	paired := continueFixture(t, rangeFixture(), "value", "key")
	membership := continueFixture(t, membershipSource, "value", "key")
	text := continueFixture(t, indexedStringSource("int", "i", "-1"), "text[i]", "key")
	for _, testCase := range []struct {
		name string
		src  string
	}{
		{"an equality that continues",
			strings.Replace(indexed, "values[i] != target", "values[i] == target", 1)},
		{"a reversed equality that continues",
			strings.Replace(paired, "value != key", "key == value", 1)},
		{"a direct not equal match",
			strings.Replace(scanFixture(), "values[i] == target", "values[i] != target", 1)},
		{"a break", strings.Replace(indexed, "\t\t\tcontinue", "\t\t\tbreak", 1)},
		{"a labeled continue", strings.NewReplacer(
			"\tfor i := 0;", "\tscan:\n\tfor i := 0;",
			"\t\t\tcontinue", "\t\t\tcontinue scan",
		).Replace(indexed)},
		{"a different element", strings.Replace(indexed, "values[i] != target", "values[0] != target", 1)},
		{"a statement before the guard", strings.NewReplacer(
			"\t\tif values[i] != target {", "\t\t_ = target\n\t\tif values[i] != target {",
		).Replace(indexed)},
		{"a statement inside the guard", strings.NewReplacer(
			"\t\t\tcontinue", "\t\t\t_ = target\n\t\t\tcontinue",
		).Replace(indexed)},
		{"an if initializer", strings.NewReplacer(
			"\t\tif values[i] != target {", "\t\tif found := values[i]; found != target {",
		).Replace(indexed)},
		{"an else branch", strings.NewReplacer(
			"\t\t\tcontinue\n\t\t}\n", "\t\t\tcontinue\n\t\t} else {\n\t\t\t_ = target\n\t\t}\n",
		).Replace(indexed)},
		{"a wrong result", strings.Replace(indexed, "\t\treturn i", "\t\treturn len(values)", 1)},
		{"a wrong index", strings.Replace(indexed, "\t\treturn i", "\t\treturn i+1", 1)},
		{"a conversion", strings.Replace(indexed, "values[i] != target", "int(values[i]) != target", 1)},
		{"a byte conversion", strings.Replace(text, "text[i] != key", "byte(text[i]) != key", 1)},
		{"an index declared outside the loop", strings.NewReplacer(
			"\tfor i := 0;", "\tvar i int\n\tfor i = 0;",
		).Replace(indexed)},
		{"an element shadowing a parameter", strings.NewReplacer(
			"for i, value := range values {", "for i, values := range values {",
			"value != key", "values != key",
		).Replace(paired)},
		{"a swapped flag", strings.Replace(membership, "\t\treturn true", "\t\treturn false", 1)},
		{"a shadowed true", strings.Replace(flag, "package demo", "package demo\nvar true = false", 1)},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			checkNoSearch(t, testCase.src)
		})
	}
}
