package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// The three shapes the M28 goal names: the two string forms of the standard
// library's helpers and the byte slice's trailing form.
const trimLeftSource = `package demo
func TrimLeading(text string, cut byte) string {
 for len(text) > 0 && text[0] == cut {
  text = text[1:]
 }
 return text
}
`

const trimRightStringSource = `package demo
func TrimTrailing(text string, cut byte) string {
 for len(text) > 0 && text[len(text)-1] == cut {
  text = text[:len(text)-1]
 }
 return text
}
`

const trimRightBytesSource = `package demo
func TrimTrailing(data []byte, cut byte) []byte {
 for len(data) > 0 && data[len(data)-1] == cut {
  data = data[:len(data)-1]
 }
 return data
}
`

// The byte slice's left-end form on its own, without the extra nil guard the
// standard library's helper carries.
const trimLeftPlainBytesSource = `package demo
func TrimLeading(data []byte, cut byte) []byte {
 for len(data) > 0 && data[0] == cut {
  data = data[1:]
 }
 return data
}
`

// The byte slice's left-end helper, which carries the nil guard outside the loop.
const trimLeftBytesSource = `package demo
func TrimLeading(data []byte, cut byte) []byte {
 for len(data) > 0 && data[0] == cut {
  data = data[1:]
 }
 if len(data) == 0 {
  return nil
 }
 return data
}
`

// The same guarded helper at the trailing end.
const trimRightBytesGuardSource = `package demo
func TrimTrailing(data []byte, cut byte) []byte {
 for len(data) > 0 && data[len(data)-1] == cut {
  data = data[:len(data)-1]
 }
 if len(data) == 0 {
  return nil
 }
 return data
}
`

// TestTrimCases covers both directions and both input types: the declaration
// states the two conditional cases over its size in bytes, the reslice update
// is the one newly bounded statement, and the declaration and its loop keep no
// single bound. The guarded rows add the nil exit between the loop and the
// return, which states its own constant check beside the two cases.
func TestTrimCases(t *testing.T) {
	for _, tc := range []struct {
		name, src, param, update, ret string
		trailing, guarded             bool
	}{
		{"a leading string trim", trimLeftSource, "text", "text = text[1:]", "return text", false, false},
		{"a trailing string trim", trimRightStringSource, "text", "text = text[:len(text)-1]", "return text", true, false},
		{"a trailing byte trim", trimRightBytesSource, "data", "data = data[:len(data)-1]", "return data", true, false},
		{"a leading byte trim", trimLeftPlainBytesSource, "data", "data = data[1:]", "return data", false, false},
		{"a guarded leading byte trim", trimLeftBytesSource, "data", "data = data[1:]", "return data", false, true},
		{"a guarded trailing byte trim", trimRightBytesGuardSource, "data", "data = data[:len(data)-1]",
			"return data", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("the fixture does not type check:\n%v", report.TypeErrors)
			}
			fn := resultAt(t, report, tc.src, "func ")
			pair := fn.Cases()
			assumptions := []string{scanLenPrecondition}
			if tc.guarded {
				assumptions = append(assumptions, scanNilPrecondition)
			}
			if pair == nil || pair.Strategy != analysis.SearchTrim || fn.Time.Supported() ||
				pair.Certainty != analysis.CertaintyConditional ||
				!slices.Equal(pair.Assumptions, assumptions) || pair.NilReturn != tc.guarded ||
				pair.Size.Definition != "n = len("+tc.param+") in bytes" ||
				pair.Best.Expression != "1" || pair.Worst.Expression != "1 + n" {
				t.Fatalf("unexpected trim cases: %s", dumpResults(report))
			}
			if tc.guarded {
				// The guarded exit is one constant check apart from the in-loop guard
				// tests, and it is what an empty remainder returns.
				best := strings.Join(pair.Best.Evidence, " ")
				if !strings.Contains(best, "returns the predeclared nil") ||
					!strings.Contains(best, "initially empty") || !strings.Contains(best, "residual slice") {
					t.Errorf("the guarded best case misstates its exit: %s", best)
				}
				worst := strings.Join(pair.Worst.Evidence, " ")
				if !strings.Contains(worst, "one further constant length test") ||
					!strings.Contains(worst, "returns the predeclared nil") {
					t.Errorf("the guarded worst case miscounts its exit: %s", worst)
				}
			} else if strings.Contains(strings.Join(pair.Worst.Evidence, " "), "constant length test") {
				t.Errorf("an unguarded pair states the guarded exit: %s", pair.Worst.Evidence)
			}
			if !pair.Valid() {
				t.Error("the stated pair does not validate")
			}
			// The worst case's counts: k matches take k updates and k + 1 guard
			// checks, stated mathematically over the size.
			worst := strings.Join(pair.Worst.Evidence, " ")
			if !strings.Contains(worst, "n matches take n updates") || !strings.Contains(worst, "n + 1 times") {
				t.Errorf("unexpected update and guard counts: %s", worst)
			}
			// The best case covers the two input extremes that stop at once.
			best := strings.Join(pair.Best.Evidence, " ")
			if !strings.Contains(best, "empty input") || !strings.Contains(best, "first tested byte differs") {
				t.Errorf("unexpected best-case evidence: %s", best)
			}
			// The update is bounded per execution: established for the leading
			// form, conditional on the one len assumption for the trailing form.
			update := resultAt(t, report, tc.src, tc.update)
			if !update.Time.Supported() || update.Time.Kind != analysis.Theta ||
				update.Time.Expression != "1" || update.Time.Growth != analysis.GrowthConstant {
				t.Errorf("the update states %s: %s", describeBound(update), update.Reason)
			}
			if tc.trailing {
				if update.Time.Certainty != analysis.CertaintyConditional || len(update.Time.Assumptions) != 1 ||
					update.Time.Assumptions[0] != scanLenPrecondition {
					t.Errorf("a trailing update states %s with %v", describeBound(update), update.Time.Assumptions)
				}
			} else if update.Time.Certainty != analysis.CertaintyEstablished || len(update.Time.Assumptions) != 0 {
				t.Errorf("a leading update states %s with %v", describeBound(update), update.Time.Assumptions)
			}
			// The return keeps the bound it already carried, and the declaration
			// and its loop state no single bound.
			returned := resultAt(t, report, tc.src, tc.ret)
			if !returned.Time.Supported() || returned.Time.Expression != "1" {
				t.Errorf("the return states %s: %s", describeBound(returned), returned.Reason)
			}
			loop := resultAt(t, report, tc.src, "for len(")
			if loop.Time.Supported() {
				t.Errorf("the loop states a single bound: %s", loop.Reason)
			}
			// The pair belongs to the declaration alone, no statement carries the
			// first-match counts of another rule, and nothing else states cases.
			for _, r := range report.Results {
				if r.Target != fn.Target && r.Search != nil {
					t.Errorf("search cases on a %s: %s", r.Kind, dumpResults(report))
				}
				if r.FirstMatchWork() != nil {
					t.Errorf("first-match counts on a %s at line %d", r.Kind, r.Target.Range.Start.Line)
				}
			}
		})
	}
}

// TestTrimSymbolCollision moves the size symbol off the parameters' own names.
func TestTrimSymbolCollision(t *testing.T) {
	src := strings.NewReplacer("text", "n", "cut", "m").Replace(trimLeftSource)
	report, _ := analyzeSource(t, src)
	fn := resultAt(t, report, src, "func ")
	pair := fn.Cases()
	if pair == nil || pair.Strategy != analysis.SearchTrim ||
		pair.Size.Definition != "N = len(n) in bytes" || pair.Best.Expression != "1" ||
		pair.Worst.Expression != "1 + N" {
		t.Fatalf("unexpected collided trim cases: %s", dumpResults(report))
	}
	worst := strings.Join(pair.Worst.Evidence, " ")
	if !strings.Contains(worst, "N matches take N updates") || !strings.Contains(worst, "N + 1 times") {
		t.Errorf("unexpected counts over the collided symbol: %s", worst)
	}
}

// TestTrimRefusesBlankName covers the blank declaration: it names no callable
// binding, so it carries no cases and its reslice update states no new cost.
func TestTrimRefusesBlankName(t *testing.T) {
	src := strings.Replace(trimLeftSource, "func TrimLeading", "func _", 1)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the fixture does not type check:\n%v", report.TypeErrors)
	}
	if fn := resultAt(t, report, src, "func "); fn.Search != nil {
		t.Errorf("a blank declaration carries the cases:\n%s", dumpResults(report))
	}
	update := resultAt(t, report, src, "text = text[1:]")
	if update.Time.Supported() {
		t.Errorf("a blank declaration bounds its update: %s", describeBound(update))
	}
}

// TestTrimCasesValidityGate refuses the forgeries the gate exists to refuse.
func TestTrimCasesValidityGate(t *testing.T) {
	report, _ := analyzeSource(t, trimLeftSource)
	pair := resultAt(t, report, trimLeftSource, "func ").Cases()
	if pair == nil || !pair.Valid() {
		t.Fatalf("the proved pair does not validate: %s", dumpResults(report))
	}
	for name, forge := range map[string]func(*analysis.SearchCases){
		"no byte unit": func(f *analysis.SearchCases) {
			f.Size.Definition = strings.TrimSuffix(f.Size.Definition, " in bytes")
		},
		"no length assumption": func(f *analysis.SearchCases) { f.Assumptions = nil },
		"an established pair": func(f *analysis.SearchCases) {
			f.Certainty = analysis.CertaintyEstablished
			f.Assumptions = nil
		},
		"a second assumption": func(f *analysis.SearchCases) {
			f.Assumptions = append(f.Assumptions, "an unrelated precondition")
		},
		"an unknown strategy": func(f *analysis.SearchCases) { f.Strategy = analysis.SearchStrategy(99) },
		"a logarithmic worst": func(f *analysis.SearchCases) { f.Worst.Growth = analysis.GrowthLogarithmic },
		"two equal cases":     func(f *analysis.SearchCases) { f.Best.Expression = f.Worst.Expression },
		"no evidence":         func(f *analysis.SearchCases) { f.Best.Evidence = nil },
	} {
		forged := *pair
		forge(&forged)
		if forged.Valid() {
			t.Errorf("accepted %s", name)
		}
	}
}

// TestTrimGuardedValidityGate covers the gate for the guarded pair, whose two
// preconditions are read in the order the analysis states them: the nil flag admits
// the file's pair and the package's pair, neither mixed and no other strategy, while
// a plain pair carries the flag on nothing.
func TestTrimGuardedValidityGate(t *testing.T) {
	const packageLen = "no file outside the checked set shadows the predeclared len"
	const packageNil = "no file outside the checked set shadows the predeclared nil"
	report, _ := analyzeSource(t, trimLeftBytesSource)
	pair := resultAt(t, report, trimLeftBytesSource, "func ").Cases()
	if pair == nil || !pair.Valid() {
		t.Fatalf("the proved guarded pair does not validate: %s", dumpResults(report))
	}
	for name, forge := range map[string]func(*analysis.SearchCases){
		"no nil assumption": func(f *analysis.SearchCases) {
			f.Assumptions = f.Assumptions[:1]
		},
		"no length assumption": func(f *analysis.SearchCases) {
			f.Assumptions = f.Assumptions[1:]
		},
		"an unrelated second assumption": func(f *analysis.SearchCases) {
			f.Assumptions = []string{scanLenPrecondition, "an unrelated precondition"}
		},
		"a third assumption": func(f *analysis.SearchCases) {
			f.Assumptions = []string{scanLenPrecondition, scanNilPrecondition, scanLenPrecondition}
		},
		"an established pair": func(f *analysis.SearchCases) {
			f.Certainty = analysis.CertaintyEstablished
		},
		"the flag cleared": func(f *analysis.SearchCases) { f.NilReturn = false },
		"another strategy": func(f *analysis.SearchCases) { f.Strategy = analysis.SearchByteSetRange },
		"a scoped length": func(f *analysis.SearchCases) {
			f.Assumptions = []string{packageLen, scanNilPrecondition}
		},
		"a scoped nil": func(f *analysis.SearchCases) {
			f.Assumptions = []string{scanLenPrecondition, packageNil}
		},
	} {
		// Each forgery replaces the assumption slice rather than writing into the
		// proved pair's own, so the map's order cannot change what a later forgery
		// reads.
		forged := *pair
		forge(&forged)
		if forged.Valid() {
			t.Errorf("accepted %s", name)
		}
	}
	// The package scope restates both preconditions together, so the pair still
	// validates once the wording is scoped on both sides at once.
	scoped := *pair
	scoped.Assumptions = []string{packageLen, packageNil}
	if !scoped.Valid() {
		t.Error("a package-scoped guarded pair does not validate")
	}
	// A plain pair carries no nil read, so the flag refuses it however well stated.
	plain, _ := analyzeSource(t, trimLeftSource)
	flagged := *resultAt(t, plain, trimLeftSource, "func ").Cases()
	flagged.NilReturn = true
	if flagged.Valid() {
		t.Error("accepted the nil read on a pair with no guarded exit")
	}
}

// TestTrimRefusals covers the near misses: a wrong type, object, operator,
// direction, index or bound, an extra statement and a shadowed length.
func TestTrimRefusals(t *testing.T) {
	const extras = "package demo\nvar alt string\nvar altBytes []byte\nvar k byte\n" +
		"type Host int\ntype Alias = string\ntype Bytes = []byte\n"
	for _, c := range []struct{ old, new string }{
		{"cut byte", "cut uint8"},
		{"cut byte", "cut byte, k int"},
		{") string {", ") (out string) {"},
		{") string {", ") Alias {"},
		{"func TrimLeading", "func (h Host) TrimLeading"},
		{"func TrimLeading(", "func TrimLeading[T any]("},
		{"len(text) > 0", "len(text) >= 0"},
		{"len(text) > 0", "len(text) > 1"},
		{"len(text) > 0", "len(alt) > 0"},
		{"package demo", "package demo\nfunc len(string) int { return 4 }"},
		{"len(text) > 0 && text[0] == cut", "text[0] == cut && len(text) > 0"},
		{"text[0] == cut", "text[1] == cut"},
		{"text[0] == cut", "text[len(text)-1] == cut"},
		{"text[0] == cut", "cut == text[0]"},
		{"text[0] == cut", "text[0] != cut"},
		{"text[0] == cut", "alt[0] == cut"},
		{"text[0] == cut", "text[0] == k"},
		{"text = text[1:]", "text = text[2:]"},
		{"text = text[1:]", "text = text[:]"},
		{"text = text[1:]", "text = alt"},
		{"text = text[1:]", "alt = text[1:]"},
		{"text = text[1:]", "text = text[1:1]"},
		{"text = text[1:]", "text = text[:len(text)-1]"},
		{"for len(text) > 0 && text[0] == cut {", "for i := 0; len(text) > 0 && text[0] == cut; i++ {"},
		{"  text = text[1:]", "  text = text[1:]\n  alt = text"},
		{"cut {\n  text = text[1:]", "cut {"},
		{"return text", "return alt"},
	} {
		checkTrimRefusal(t, trimLeftSource, c.old, c.new, extras)
	}
	for _, c := range []struct{ old, new string }{
		{"data []byte", "data Bytes"},
		{") []byte {", ") Bytes {"},
		{"data[len(data)-1] == cut", "data[len(data)-2] == cut"},
		{"data[len(data)-1] == cut", "data[0] == cut"},
		{"data = data[:len(data)-1]", "data = data[:len(data)-2]"},
		{"data = data[:len(data)-1]", "data = data[1:]"},
		{"data = data[:len(data)-1]", "data = data[:len(data)-1:len(data)]"},
		{"len(data) > 0", "len(altBytes) > 0"},
		{"data[:len(data)-1]", "altBytes[:len(altBytes)-1]"},
		{"return data", "return altBytes"},
	} {
		checkTrimRefusal(t, trimRightBytesSource, c.old, c.new, extras)
	}
}

// TestTrimGuardedRefusals covers the near misses beside the admitted guarded exit:
// a wrong guard operand, operator or effect, an initializer on the check, an
// aliased input, the predeclared nil shadowed by a legal declaration, a shadowed
// len, and the old hazard of any other statement between the loop and the return.
func TestTrimGuardedRefusals(t *testing.T) {
	const extras = "package demo\nvar alt string\nvar altBytes []byte\nvar k byte\n" +
		"type Host int\ntype Bytes = []byte\n"
	for _, base := range []string{trimLeftBytesSource, trimRightBytesGuardSource} {
		for _, c := range []struct{ old, new string }{
			{"if len(data) == 0 {", "if len(altBytes) == 0 {"},
			{"if len(data) == 0 {", "if len(data) == 1 {"},
			{"if len(data) == 0 {", "if len(data) != 0 {"},
			{"if len(data) == 0 {", "if 0 == len(data) {"},
			{"if len(data) == 0 {", "if data == nil {"},
			{"if len(data) == 0 {", "if cut == 0 {"},
			{"if len(data) == 0 {", "if len(string(data)) == 0 {"},
			{"if len(data) == 0 {", "if altBytes = nil; len(data) == 0 {"},
			{"if len(data) == 0 {", "for len(data) == 0 {"},
			{"  return nil\n }", "  alt = string(data)\n  return nil\n }"},
			{"  return nil\n }", "  return nil\n} else {\n }"},
			{"  return nil\n }", "  return altBytes\n }"},
			{"if len(data) == 0 {\n  return nil\n }\n return data", "alt = string(data)\n return data"},
		} {
			checkTrimRefusal(t, base, c.old, c.new, extras)
		}
	}
	// Bytes is an alias of []byte, not a string: the exit admits the plain spelling
	// every byte rule requires and no aliased one.
	checkTrimRefusal(t, trimLeftBytesSource, "data []byte", "data Bytes", extras)
	// The exit has to follow the loop: moved before it, the same check would miss
	// the remainder the traversal consumed and leave that input to the final return.
	checkTrimRefusal(t, trimLeftBytesSource,
		"for len(data) > 0 && data[0] == cut {\n  data = data[1:]\n }\n if len(data) == 0 {\n  return nil\n }",
		"if len(data) == 0 {\n  return nil\n }\n for len(data) > 0 && data[0] == cut {\n  data = data[1:]\n }",
		extras)
	// A shadowed len resolves to a function rather than the built-in, so neither the
	// loop guard nor the exit guard proves.
	for _, base := range []string{trimLeftBytesSource, trimRightBytesGuardSource} {
		checkTrimRefusal(t, base, "package demo",
			"package demo\nfunc len(x []byte) int { return 4 }\n", extras)
	}
	// A package-level nil is a legal declaration that shadows the predeclared nil,
	// so the exit's nil names that variable and not the value the proof assumes.
	checkTrimRefusal(t, trimLeftBytesSource, "package demo", "package demo\nvar nil []byte\n", extras)
}

func checkTrimRefusal(t *testing.T, base, old, new, extras string) {
	t.Helper()
	src := strings.Replace(base, old, new, 1)
	if src == base {
		t.Errorf("the near miss %q matches nothing", old)
	}
	checkNoSearch(t, strings.Replace(src, "package demo", extras, 1))
}
