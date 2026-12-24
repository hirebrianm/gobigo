package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// rangeFixture is the canonical first-match range scan, with each case's substitutions
// applied in order.
func rangeFixture(options ...nestedFixtureOption) string {
	src := `package demo

func Lookup(values []int, key int) int {
	for i, value := range values {
		if value == key {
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

func checkRangeSearch(t *testing.T, src string, strategy analysis.SearchStrategy, size analysis.Dimension) {
	t.Helper()
	report, _ := analyzeSource(t, src)
	result := resultAt(t, report, src, "func ")
	pair := result.Cases()
	if report.IllTyped || pair == nil || pair != result.Search || result.Time.Supported() ||
		pair.Strategy != strategy || pair.Certainty != analysis.CertaintyEstablished ||
		len(pair.Assumptions) != 0 || strings.Contains(result.Reason, "Θ") {
		t.Fatalf("unexpected result:\n%s", dumpResults(report))
	}

	if pair.Size != size || pair.Best.Expression != "1" || pair.Best.Growth != analysis.GrowthConstant ||
		pair.Worst.Expression != "1 + "+size.Symbol || pair.Worst.Growth != analysis.GrowthLinear {
		t.Errorf("unexpected cases: %+v", pair)
	}
	worst := strings.Join(pair.Worst.Evidence, " ")
	if !strings.Contains(worst, "1 to "+size.Symbol) || !strings.Contains(worst, "early match") ||
		!strings.Contains(worst, "absent") || strings.Contains(worst, "runs exactly") ||
		strings.Contains(worst+strings.Join(pair.Best.Evidence, " "), "len(") {
		t.Errorf("unexpected range evidence: %s", worst)
	}
	if strategy == analysis.SearchRuneRange && (!strings.Contains(worst, "byte offset") ||
		!strings.Contains(worst, "invalid UTF-8") || !strings.Contains(worst, "ceil("+size.Symbol+"/4)") ||
		strings.Contains(worst, "all "+size.Symbol+" byte steps")) {
		t.Errorf("unexpected rune evidence: %s", worst)
	}
	if strategy == analysis.SearchByteRange && (!strings.Contains(worst, "one byte") ||
		!strings.Contains(worst, "decodes no runes") || strings.Contains(worst, "string")) {
		t.Errorf("unexpected byte evidence: %s", worst)
	}
	for _, child := range report.Results {
		if child.Target != result.Target && child.Search != nil {
			t.Errorf("cases leaked to %s", child.Kind)
		}
	}
	checkRangeSpace(t, result, strategy)
}

// checkRangeSpace asserts the storage record a proved range search states beside its
// cases: the shared declaration-only record — whose measures cite no size, so an empty
// input and a miss add nothing — plus the rule's own clause in the joint evidence.
func checkRangeSpace(t *testing.T, result analysis.Result, strategy analysis.SearchStrategy) {
	t.Helper()
	requireLoopReuseSpace(t, result.Name, result.Space, "never duplicates the input backing storage")
	for _, measure := range []analysis.Bound{result.Space.Additional, result.Space.Output} {
		if measure.Dimension.Name != "" || measure.Dimension.Symbol != "" ||
			measure.Dimension.Definition != "" || measure.InnerDimension.Name != "" ||
			measure.InnerDimension.Symbol != "" {
			t.Errorf("the %v space measure of the %v search cites a size: %+v", strategy, result.Name, measure)
		}
	}
	joined := strings.Join(result.Space.Evidence, " ")
	for _, want := range []string{"fixed number of scalar values", "early return", "rune decoding"} {
		if !strings.Contains(joined, want) {
			t.Errorf("the space evidence of the %v search lacks %q: %q", strategy, want, result.Space.Evidence)
		}
	}
}

func TestRangeSearchCases(t *testing.T) {
	for _, tc := range []struct{ name, src, param, symbol string }{
		{"n", rangeFixture(), "values", "n"},
		{"m", strings.ReplaceAll(rangeFixture(), "values", "n"), "n", "m"},
		{"m, renamed value", strings.NewReplacer("value :=", "n :=", "value ==", "n ==").Replace(rangeFixture()), "values", "m"},
		{"k", strings.NewReplacer("values", "n", "key", "m", "value", "N", "for i,", "for M,", "return i", "return M").Replace(rangeFixture()), "n", "k"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			size := analysis.Dimension{Name: tc.param, Symbol: tc.symbol, Definition: tc.symbol + " = len(" + tc.param + ")"}
			checkRangeSearch(t, tc.src, analysis.SearchRange, size)
		})
	}
	t.Run("key on the left", func(t *testing.T) {
		size := analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"}
		swapped, _ := checkKeyFirst(t, rangeFixture(), "value", "key")
		checkRangeSearch(t, swapped, analysis.SearchRange, size)
	})
}

func TestRangeSearchGate(t *testing.T) {
	for _, src := range []string{rangeFixture(), runeFixture(), scanFixture(), binarySearchFixture(), bytePairSource} {
		report, _ := analyzeSource(t, src)
		pair := resultAt(t, report, src, "func ").Cases()
		if pair == nil {
			t.Fatalf("missing cases:\n%s", dumpResults(report))
		}
		if pair.Strategy != analysis.SearchRange && pair.Strategy != analysis.SearchRuneRange &&
			pair.Strategy != analysis.SearchByteRange {
			if pair.Certainty != analysis.CertaintyConditional || len(pair.Assumptions) != 1 ||
				pair.Assumptions[0] != scanLenPrecondition {
				t.Errorf("missing len assumption: %+v", pair)
			}
			forged := *pair
			forged.Strategy = analysis.SearchRange
			if forged.Valid() {
				t.Error("conditional cases accepted for range")
			}
			continue
		}
		other := analysis.SearchScan
		if pair.Strategy == analysis.SearchRuneRange || pair.Strategy == analysis.SearchByteRange {
			other = analysis.SearchRange
		}
		for name, change := range map[string]func(*analysis.SearchCases){
			"conditional":      func(f *analysis.SearchCases) { f.Certainty = analysis.CertaintyConditional },
			"assumption":       func(f *analysis.SearchCases) { f.Assumptions = []string{scanLenPrecondition} },
			"strategy":         func(f *analysis.SearchCases) { f.Strategy = other },
			"worst":            func(f *analysis.SearchCases) { f.Worst.Growth = analysis.GrowthLogarithmic },
			"best":             func(f *analysis.SearchCases) { f.Best.Expression = "1 + n" },
			"extra unit":       func(f *analysis.SearchCases) { f.Size.Definition += " in bytes" },
			"mismatched input": func(f *analysis.SearchCases) { f.Size.Name = "bad" },
			"equal":            func(f *analysis.SearchCases) { f.Worst.Expression = f.Best.Expression },
		} {
			forged := *pair
			change(&forged)
			if forged.Valid() {
				t.Errorf("accepted forged %s", name)
			}
		}
	}
}

func TestRangeSearchRefusesNeighbouringShapes(t *testing.T) {
	testCases := []struct {
		name    string
		options []nestedFixtureOption
	}{
		{"another slice", []nestedFixtureOption{replace("package demo", "package demo\nvar xs []int"), replace("range values", "range xs")}},
		{"another key", []nestedFixtureOption{replace("value == key", "value == i")}},
		{"another value", []nestedFixtureOption{replace("package demo", "package demo\nvar x int"), replace("i, value :=", "i, _ :="), replace("value == key", "x == key")}},
		{"another sentinel", []nestedFixtureOption{replace("return -1", "return 0")}},
		{"assignment", []nestedFixtureOption{replace("package demo", "package demo\nvar i,value int"), replace("i, value :=", "i, value =")}},
		{"another operator", []nestedFixtureOption{replace("value == key", "value != key")}},
		{"a reversed not equal", []nestedFixtureOption{replace("value == key", "key != value")}},
		{"a reversed transformed operand", []nestedFixtureOption{replace("value == key", "key == value+1")}},
		{"an if initializer", []nestedFixtureOption{
			replace("if value == key {", "if v := value; v == key {"),
		}},
		{"an else branch", []nestedFixtureOption{
			replace("\t\t\treturn i\n\t\t}", "\t\t\treturn i\n\t\t} else {\n\t\t\t_ = key\n\t\t}"),
		}},
		{"a statement inside the loop", []nestedFixtureOption{
			replace("\t\tif value == key {", "\t\t_ = key\n\t\tif value == key {"),
		}},
		{"a shifted index", []nestedFixtureOption{
			replace("for i, value := range values {", "for i := range values {"),
			replace("if value == key {", "if values[i+1] == key {"),
		}},
		{"an element shadowing a parameter", []nestedFixtureOption{
			replace("for i, value := range values {", "for i, values := range values {"),
			replace("if value == key {", "if values == key {"),
		}},
		{"a wrong returned index", []nestedFixtureOption{replace("return i", "return i + 1")}},
		{"a named slice type", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype ints []int\n"),
			replace("values []int", "values ints"),
		}},
		{"an array parameter", []nestedFixtureOption{replace("values []int", "values [4]int")}},
		{"a named element type", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype count int\n"),
			replace("values []int", "values []count"),
			replace("key int) int", "key count) int"),
		}},
		{"a method", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype demo struct{}\n"),
			replace("func Lookup(", "func (box demo) Lookup("),
		}},
		{"a generic declaration", []nestedFixtureOption{replace("func Lookup(", "func Lookup[T any](")}},
		{"a scan in a closure", []nestedFixtureOption{
			replace("func Lookup(values []int, key int) int {", "var scan = func(values []int, key int) int {"),
			replace("\treturn -1\n}", "\treturn -1\n}\n\nvar _ = scan\n"),
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			src := rangeFixture(testCase.options...)
			checkNoSearch(t, src)
		})
	}
}

func checkNoSearch(t *testing.T, src string) {
	t.Helper()
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the fixture does not type check:\n%v", report.TypeErrors)
	}
	for _, result := range report.Results {
		if result.Search != nil {
			t.Errorf("a %s carries the cases:\n%s", result.Kind, dumpResults(report))
		}
	}
}

// TestRangeSearchRefusalStatesNoSpace covers the refused shape's storage: a
// declaration the range rule rejects states no cases and no space record of its
// own, while a helper a near miss may add keeps whatever another rule proves.
func TestRangeSearchRefusalStatesNoSpace(t *testing.T) {
	src := rangeFixture(replace("return -1", "return 0"))
	report, _ := analyzeSource(t, src)
	result := resultAt(t, report, src, "func ")
	if result.Search != nil || result.Space != nil {
		t.Errorf("the refused shape states cases or space:\n%s", dumpResults(report))
	}
}

const membershipSource = `package demo

func Contains(values []int, key int) bool {
	for _, value := range values {
		if value == key {
			return true
		}
	}
	return false
}
`

func TestRangeMembership(t *testing.T) {
	runes := strings.Replace(membershipSource, "values []int, key int", "values string, key rune", 1)
	for _, tc := range []struct {
		name, src string
		strategy  analysis.SearchStrategy
		unit      string
	}{
		{"slice", membershipSource, analysis.SearchRange, ""},
		{"string", runes, analysis.SearchRuneRange, " in bytes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			size := analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)" + tc.unit}
			checkRangeSearch(t, tc.src, tc.strategy, size)
			swapped, _ := checkKeyFirst(t, tc.src, "value", "key")
			checkRangeSearch(t, swapped, tc.strategy, size)
			short := strings.ReplaceAll(tc.src, "values", "n")
			checkRangeSearch(t, short, tc.strategy, analysis.Dimension{Name: "n", Symbol: "m", Definition: "m = len(n)" + tc.unit})
			collisions := strings.NewReplacer("values", "n", "key", "m", "value", "N").Replace(tc.src)
			checkRangeSearch(t, collisions, tc.strategy, analysis.Dimension{Name: "n", Symbol: "M", Definition: "M = len(n)" + tc.unit})

			for _, change := range []struct{ name, old, replacement string }{
				{"named result", ") bool {", ") (found bool) {"},
				{"wrong match", "return true", "return false"},
				{"wrong miss", "return false", "return true"},
				{"shadowed true", "package demo", "package demo\nvar true = false"},
				{"shadowed false", "package demo", "package demo\nvar false = true"},
				{"shadowed bool", "package demo", "package demo\ntype bool interface{}"},
				{"match expression", "return true", "return !false"},
				{"miss expression", "return false", "return !true"},
				{"shadowed parameter", "_, value := range values {\n\t\tif value", "_, values := range values {\n\t\tif values"},
			} {
				t.Run(change.name, func(t *testing.T) {
					checkNoSearch(t, strings.Replace(tc.src, change.old, change.replacement, 1))
				})
			}
			reversed := strings.NewReplacer("return true", "return false", "return false", "return true")
			checkNoSearch(t, reversed.Replace(tc.src))
			checkNoSearch(t, strings.Replace(tc.src, "return true", "return found()", 1)+"\nfunc found() bool {return false}\n")
		})
	}
	checkNoSearch(t, strings.Replace(membershipSource, "_, value :=", "value, _ :=", 1))
}

// indexedRangeSource is the single-variable first-match scan: the guard reads
// the slice at the loop's own index instead of a paired element.
const indexedRangeSource = `package demo

func Lookup(values []int, key int) int {
	for i := range values {
		if values[i] == key {
			return i
		}
	}
	return -1
}
`

const indexedMembershipSource = `package demo

func Contains(values []int, key int) bool {
	for i := range values {
		if values[i] == key {
			return true
		}
	}
	return false
}
`

const stringRangeSource = `package demo

func Locate(text string, key rune) int {
	for i := range text {
		if text[i] == key {
			return i
		}
	}
	return -1
}
`

func TestIndexedRangeSearch(t *testing.T) {
	size := analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"}
	checkRangeSearch(t, indexedRangeSource, analysis.SearchRange, size)
	checkRangeSearch(t, indexedMembershipSource, analysis.SearchRange, size)
	swapped, _ := checkKeyFirst(t, indexedRangeSource, "values[i]", "key")
	checkRangeSearch(t, swapped, analysis.SearchRange, size)
	swapped, _ = checkKeyFirst(t, indexedMembershipSource, "values[i]", "key")
	checkRangeSearch(t, swapped, analysis.SearchRange, size)

	rename := strings.NewReplacer(
		"values []int", "n []int",
		"key int", "m int",
		"== key", "== m",
		"for i := range values", "for N := range n",
		"values[i]", "n[N]",
		"return i", "return N",
	)
	collision := analysis.Dimension{Name: "n", Symbol: "M", Definition: "M = len(n)"}
	checkRangeSearch(t, rename.Replace(indexedRangeSource), analysis.SearchRange, collision)
	checkRangeSearch(t, rename.Replace(indexedMembershipSource), analysis.SearchRange, collision)
}

func TestIndexedRangeSearchRefusals(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"an index and return mismatch", strings.Replace(indexedRangeSource, "return i", "return key", 1)},
		{"an unsafe index", strings.NewReplacer(
			"func Lookup(values []int, key int) int {", "func Lookup(values []int, key int) int {\n\tvar i int",
			"for i := range values {", "for i = range values {",
		).Replace(indexedRangeSource)},
		{"a wrong base", strings.NewReplacer(
			"package demo", "package demo\nvar xs []int",
			"values[i]", "xs[i]",
		).Replace(indexedRangeSource)},
		{"a changed key", strings.Replace(indexedRangeSource, "values[i] == key", "values[i] == i", 1)},
		{"a reversed wrong binding", strings.NewReplacer(
			"package demo", "package demo\nvar xs []int",
			"values[i] == key", "key == xs[i]",
		).Replace(indexedRangeSource)},
		{"a reversed key compared with itself", strings.Replace(indexedRangeSource, "values[i] == key", "key == key", 1)},
		{"a reversed comparison at another index", strings.Replace(indexedRangeSource, "values[i] == key", "key == values[0]", 1)},
		{"a reversed comparison against a call", strings.Replace(indexedRangeSource, "values[i] == key", "key == len(values)", 1)},
		{"a reversed not equal", strings.Replace(indexedRangeSource, "values[i] == key", "key != values[i]", 1)},
		{"another sentinel", strings.Replace(indexedRangeSource, "return -1", "return 0", 1)},
		{"a shadowed index", strings.NewReplacer(
			"for i := range values {", "for key := range values {",
			"values[i]", "values[key]",
			"return i", "return key",
		).Replace(indexedRangeSource)},
		{"a wrong match", strings.Replace(indexedMembershipSource, "return true", "return false", 1)},
		{"a shadowed true", strings.Replace(indexedMembershipSource, "package demo", "package demo\nvar true = false", 1)},
		{"a named result", strings.Replace(indexedMembershipSource, ") bool {", ") (found bool) {", 1)},
		{"a string range", strings.Replace(stringRangeSource, "text[i] == key", "text[i] == byte(key)", 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkNoSearch(t, tc.src)
		})
	}
}

func TestIndexedRangeSearchRefusesIllTyped(t *testing.T) {
	for _, src := range []string{
		strings.Replace(indexedRangeSource, "key int) int", "key string) int", 1),
		stringRangeSource,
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

// bytePairSource is the canonical first-match range over a byte slice. The
// flag and single-index forms derive from it.
const bytePairSource = `package demo

func Find(data []byte, key byte) int {
	for i, b := range data {
		if b == key {
			return i
		}
	}
	return -1
}
`

var (
	byteFlagReplacement = strings.NewReplacer(
		"for i, b := range data {", "for _, b := range data {",
		") int {", ") bool {", "return i", "return true", "return -1", "return false",
	)
	byteIndexedReplacement = strings.NewReplacer(
		"for i, b := range data {", "for i := range data {",
		"if b == key {", "if data[i] == key {",
	)
)

// TestByteRangeSearch covers the four well-typed byte range forms with the key on either
// side of the equality, the names they may use and the len shadowing that cannot reach
// them.
func TestByteRangeSearch(t *testing.T) {
	size := analysis.Dimension{Name: "data", Symbol: "n", Definition: "n = len(data) in bytes"}
	indexed := byteIndexedReplacement.Replace(bytePairSource)
	for _, tc := range []struct{ name, src, operand string }{
		{"pair index", bytePairSource, "b"},
		{"pair flag", byteFlagReplacement.Replace(bytePairSource), "b"},
		{"single index", indexed, "data[i]"},
		{"single index flag", byteFlagReplacement.Replace(indexed), "data[i]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkRangeSearch(t, tc.src, analysis.SearchByteRange, size)
			swapped, _ := checkKeyFirst(t, tc.src, tc.operand, "key")
			checkRangeSearch(t, swapped, analysis.SearchByteRange, size)
		})
	}
	t.Run("collision names", func(t *testing.T) {
		collisions := strings.NewReplacer(
			"data []byte, key byte", "n []byte, m byte",
			"for i, b := range data {", "for i, N := range n {",
			"if b == key {", "if N == m {",
		).Replace(bytePairSource)
		checkRangeSearch(t, collisions, analysis.SearchByteRange,
			analysis.Dimension{Name: "n", Symbol: "M", Definition: "M = len(n) in bytes"})
	})
	t.Run("a shadowed len", func(t *testing.T) {
		// The range never reads the built-in len, so a package-level
		// declaration of the same name leaves the established cases alone.
		// It trails the searched declaration, which stays the first anchor.
		shadowed := bytePairSource + "\nfunc len(data []byte) int { return 0 }\n"
		checkRangeSearch(t, shadowed, analysis.SearchByteRange, size)
	})
}

func TestByteRangeGateRefusesAnElementSize(t *testing.T) {
	report, _ := analyzeSource(t, bytePairSource)
	record := resultAt(t, report, bytePairSource, "func ").Cases()
	if record == nil {
		t.Fatalf("the declaration carries no cases:\n%s", dumpResults(report))
	}
	broken := *record
	broken.Size.Definition = "n = len(data)"
	if broken.Valid() {
		t.Error("a byte range accepted an element size")
	}
}

func TestByteRangeSearchRefusesNearMisses(t *testing.T) {
	// A (string, byte) range is syntactically correct, but its single-index
	// form visits only the start of each rune and skips continuation bytes,
	// so it can skip bytes inside a rune.
	const stringByteRange = `package demo

func Find(text string, key byte) int {
	for i := range text {
		if text[i] == key {
			return i
		}
	}
	return -1
}
`
	flag := byteFlagReplacement.Replace(bytePairSource)
	for _, tc := range []struct{ name, src string }{
		{"a string range with a byte key", stringByteRange},
		{"a uint8 spelling", strings.NewReplacer(
			"[]byte", "[]uint8", "key byte", "key uint8",
		).Replace(bytePairSource)},
		{"a shadowed byte", strings.Replace(bytePairSource, "package demo",
			"package demo\n\ntype byte = uint8", 1)},
		{"a defined byte type", strings.NewReplacer(
			"package demo", "package demo\n\ntype myByte byte",
			"data []byte, key byte", "data []myByte, key myByte",
		).Replace(bytePairSource)},
		{"a named slice type", strings.NewReplacer(
			"package demo", "package demo\n\ntype bytes []byte",
			"data []byte", "data bytes",
		).Replace(bytePairSource)},
		{"a shifted index", strings.Replace(
			byteIndexedReplacement.Replace(bytePairSource), "if data[i] ==", "if data[i+1] ==", 1)},
		{"another slice", strings.NewReplacer(
			"package demo", "package demo\n\nvar other []byte",
			"range data", "range other",
		).Replace(bytePairSource)},
		{"an assignment", strings.NewReplacer(
			"package demo", "package demo\n\nvar i int\nvar b byte",
			"i, b := range", "i, b = range",
		).Replace(bytePairSource)},
		{"a reversed not equal", strings.Replace(bytePairSource, "b == key", "key != b", 1)},
		{"a reversed transformed operand", strings.Replace(bytePairSource, "b == key", "key == b+1", 1)},
		{"a reversed comparison over another slice", strings.NewReplacer(
			"package demo", "package demo\n\nvar others []byte",
			"data[i] == key", "key == others[i]",
		).Replace(byteIndexedReplacement.Replace(bytePairSource))},
		{"a reversed key compared with itself", strings.Replace(
			byteIndexedReplacement.Replace(bytePairSource), "data[i] == key", "key == key", 1)},
		{"a reversed string range with a byte key",
			strings.Replace(stringByteRange, "text[i] == key", "key == text[i]", 1)},
		{"a wrong returned index", strings.Replace(bytePairSource, "return i", "return i + 1", 1)},
		{"another sentinel", strings.Replace(bytePairSource, "return -1", "return 0", 1)},
		{"a swapped flag", strings.NewReplacer(
			"return true", "return false",
			"return false", "return true",
		).Replace(flag)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkNoSearch(t, tc.src)
		})
	}
}
