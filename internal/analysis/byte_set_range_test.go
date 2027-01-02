package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// delimiterSource is the first pinned shape: the guard steps over every byte but a
// fixed set of them, and the exhaustion path hands back the built-in length of the
// same input.
const delimiterSource = `package demo

func TokenEnd(data []byte) int {
	for i, c := range data {
		if c != 32 && c != 10 && c != 13 && c != 9 && c != 44 && c != 125 && c != 93 {
			continue
		}
		return i
	}
	return len(data)
}
`

// delimiterGuard is the conjunction that shape spells, kept as one string so a near
// miss varies the guard alone.
const delimiterGuard = "c != 32 && c != 10 && c != 13 && c != 9 && c != 44 && c != 125 && c != 93"

// whitespaceSource is the second pinned shape: the guard steps over a fixed set of
// bytes, the scan hands back the first byte it does not step over, and the exhaustion
// path is a literal, so no built-in name is read on either path.
const whitespaceSource = `package demo

func NextToken(data []byte) int {
	for i, c := range data {
		if c == ' ' || c == '\n' || c == '\r' || c == '\t' {
			continue
		}
		return i
	}
	return -1
}
`

// mixedSource is a guard no other fixture spells: parentheses, both comparison
// operators, both literal kinds, the two edge bytes of the domain and a positive
// literal fallback.
const mixedSource = `package demo

func Edges(data []byte) int {
	for i, c := range data {
		if (c != 0 && c != 255) || c == '\t' {
			continue
		}
		return i
	}
	return 7
}
`

// callbackParameterSource carries an unused callback parameter beside the scan. Nothing
// the proof reads reaches the parameter, so the cases are the ones the scan proves alone;
// a guard that called it instead is a near miss.
const callbackParameterSource = `package demo

func TokenEnd(data []byte, done func([]byte) int) int {
	for i, c := range data {
		if c != 32 && c != 10 {
			continue
		}
		return i
	}
	return len(data)
}
`

// shadowedFormalSource carries an unused formal whose name the range's own index shadows.
// The range declares a fresh index, so the signature spends nothing the proof reads and
// the size symbol is still free.
const shadowedFormalSource = `package demo

func TokenEnd(i int, data []byte) int {
	for i, c := range data {
		if c != 32 {
			continue
		}
		return i
	}
	return len(data)
}
`

// singleIndexSource reads the input at the loop's own index instead of pairing the
// element, so the guard is over an indexed read and not over the element.
const singleIndexSource = `package demo

func TokenEnd(data []byte) int {
	for i := range data {
		if data[i] != 32 {
			continue
		}
		return i
	}
	return len(data)
}
`

// declarationReason is the reason the declaration reports beside its two cases, and it
// names neither certainty: the pair is established for a literal fallback and conditional
// for a len one, and this one reason is printed beside both.
const declarationReason = "a first match can stop the scan early, so no single tight bound covers every input"

// TestByteSetRangeStatesItsTwoCases covers both pinned shapes, one guard no fixture above
// spells, a declaration carrying an unused callback beside the scan, and one whose unused
// formal the range's index shadows.
//
// Reasoning: the guard partitions the 256 byte values and both halves are reachable, so
// one input ends the scan at its first byte and another runs it to the end at every
// length. The worst case is an upper bound and the best case does not cover the input,
// so the declaration states no single time beside the two cases, and the pair claims no
// comparison count because the guard short circuits. Only the shape that reads the
// built-in len on exhaustion is conditional, and it carries that one named precondition.
func TestByteSetRangeStatesItsTwoCases(t *testing.T) {
	for _, testCase := range []struct {
		name, src   string
		readsLength bool
	}{
		{"a conjunction of delimiters", delimiterSource, true},
		{"a disjunction of bytes", whitespaceSource, false},
		{"a mixed guard", mixedSource, false},
		{"an unused callback beside the scan", callbackParameterSource, true},
		{"an unused formal the index shadows", shadowedFormalSource, true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			if report.IllTyped {
				t.Fatalf("the fixture does not type check:\n%v", report.TypeErrors)
			}
			result := resultAt(t, report, testCase.src, "func ")
			pair := result.Cases()
			if pair == nil || pair != result.Search || result.Time.Supported() ||
				pair.Strategy != analysis.SearchByteSetRange || pair.LengthRead != testCase.readsLength {
				t.Fatalf("unexpected result:\n%s", dumpResults(report))
			}
			size := analysis.Dimension{Name: "data", Symbol: "n", Definition: "n = len(data) in bytes"}
			if pair.Size != size || pair.Best.Expression != "1" || pair.Best.Growth != analysis.GrowthConstant ||
				pair.Worst.Expression != "1 + n" || pair.Worst.Growth != analysis.GrowthLinear {
				t.Errorf("unexpected cases: %+v", pair)
			}
			// The reason is printed beside a bound that renders as unknown, so it
			// states neither certainty: these fixtures include established pairs
			// and conditional ones alike, and the reason is the same for both.
			if result.Reason != declarationReason {
				t.Errorf("the reason states more than the two cases:\n%s", dumpResults(report))
			}
			if testCase.readsLength {
				if pair.Certainty != analysis.CertaintyConditional || len(pair.Assumptions) != 1 ||
					pair.Assumptions[0] != scanLenPrecondition {
					t.Errorf("the len read is not conditional on the one named precondition: %+v", pair)
				}
			} else if pair.Certainty != analysis.CertaintyEstablished || len(pair.Assumptions) != 0 {
				t.Errorf("a literal fallback states a precondition: %+v", pair)
			}
			checkByteSetEvidence(t, pair, testCase.readsLength)
			// The two cases qualify an unknown single time and nothing else: no
			// statement of this declaration carries them, and no statement count
			// rides along, because the guard's short circuiting leaves the number
			// of comparisons per step to the byte.
			for _, child := range report.Results {
				if child.Target == result.Target {
					continue
				}
				if child.Search != nil || child.FirstMatchWork() != nil {
					t.Errorf("the pair or a count leaked to a %s: %s", child.Kind, dumpResults(report))
				}
			}
		})
	}
}

// checkByteSetEvidence reads the two cases' clauses and checks the facts the pair owes:
// a witness for each family, the constant work of one step, no comparison count, and no
// clause that names one of the guard's own literals.
func checkByteSetEvidence(t *testing.T, pair *analysis.SearchCases, readsLength bool) {
	t.Helper()
	best := strings.Join(pair.Best.Evidence, " ")
	worst := strings.Join(pair.Worst.Evidence, " ")
	for _, want := range []string{"descriptor once", "fixed setup", "first byte", "closing return"} {
		if !strings.Contains(best, want) {
			t.Errorf("the best case lacks %q: %q", want, pair.Best.Evidence)
		}
	}
	// An empty input still runs the closing return, so no clause may call the front
	// hit the only setup an input pays or rank one input below another.
	if strings.Contains(best, "cheaper") {
		t.Errorf("the best case ranks one input below another: %q", pair.Best.Evidence)
	}
	for _, want := range []string{"skipped bytes", "last byte", "one step per byte",
		"no exact comparison count"} {
		if !strings.Contains(worst, want) {
			t.Errorf("the worst case lacks %q: %q", want, pair.Worst.Evidence)
		}
	}
	if readsLength {
		if !strings.Contains(worst, "predeclared len") {
			t.Errorf("the len fallback is not named: %q", pair.Worst.Evidence)
		}
	} else if strings.Contains(best+worst, "len(") || strings.Contains(worst, "predeclared") {
		t.Errorf("a literal fallback claims a built-in read: %q", pair.Worst.Evidence)
	}
	for _, literal := range []string{"32", "13", "125", "' '", "'\\t'"} {
		if strings.Contains(best+worst, literal) {
			t.Errorf("the evidence names one of the guard's literals %q", literal)
		}
	}
	if !strings.Contains(pair.Best.Reason, "one step") ||
		!strings.Contains(pair.Worst.Reason, "full scan") {
		t.Errorf("unexpected reasons: %q and %q", pair.Best.Reason, pair.Worst.Reason)
	}
}

// TestByteSetRangeRefusesNearMisses changes one premise of a verified control at a time.
//
// Every fixture parses and type checks, so each refusal names a premise this rule
// claims and not a defect in the source: the two guards that reach only one family, a
// term the rule does not read even behind a short circuit, a guard that calls the
// callback parameter an unused neighbour declares, a guard over anything but the
// element, a body that lets the input change, a closing return that reads or traps,
// and the declaration shapes the shared readiness gate already refuses.
func TestByteSetRangeRefusesNearMisses(t *testing.T) {
	call := strings.Replace(delimiterSource, delimiterGuard, "isDelimiter(c)", 1) +
		"\nfunc isDelimiter(c byte) bool { return c == 32 }\n"
	called := strings.Replace(callbackParameterSource, "c != 32 && c != 10", "c != 32 && done(data) != 0", 1)
	named := strings.NewReplacer("package demo", "package demo\n\nconst space = 32",
		"c != 32", "c != space").Replace(delimiterSource)
	rewritten := strings.Replace(delimiterSource, "for i, c := range data {",
		"data = data[1:]\n\tfor i, c := range data {", 1)
	stored := strings.NewReplacer("\t\tif c != 32", "\t\tdata[i] = c\n\t\tif c != 32").Replace(delimiterSource)
	extended := strings.Replace(delimiterSource, "return len(data)",
		"total := len(data)\n\treturn total", 1)
	shadowed := delimiterSource + "\nfunc len(data []byte) int { return 0 }\n"
	labeled := strings.NewReplacer("for i, c := range data {", "scan:\n\tfor i, c := range data {",
		"continue", "continue scan").Replace(delimiterSource)
	for _, testCase := range []struct{ name, src string }{
		{"a universal guard", strings.Replace(delimiterSource, delimiterGuard, "c == 32 || c != 32", 1)},
		{"a contradictory guard", strings.Replace(delimiterSource, delimiterGuard, "c != 32 && c == 32", 1)},
		{"the element compared with itself", strings.Replace(delimiterSource, "c != 32", "c != c", 1)},
		{"an unsupported operator", strings.Replace(delimiterSource, "c != 32", "c < 32", 1)},
		// The unsupported term sits on the right of the || and the front term is a
		// decided one, so both byte families are reachable and the refusal names
		// that term alone rather than an empty set.
		{"an unsupported term behind a short circuit",
			strings.Replace(delimiterSource, delimiterGuard, "c == 10 || (c != 10 && c < 32)", 1)},
		{"a named constant instead of a literal", named},
		{"a call in the guard", call},
		{"a guard that calls the callback parameter", called},
		{"an indexed read in the guard", strings.Replace(delimiterSource, "c != 32", "data[i] != 32", 1)},
		{"another slice", strings.NewReplacer("package demo", "package demo\n\nvar others []byte",
			"range data", "range others").Replace(delimiterSource)},
		{"a conversion of the element", strings.Replace(delimiterSource, "c != 32", "byte(c) != 32", 1)},
		{"a store into the input inside the loop", stored},
		{"a rewrite of the input before the scan", rewritten},
		{"a statement between the loop and the closing return", extended},
		{"a single-index range", singleIndexSource},
		{"a wrong index", strings.Replace(delimiterSource, "return i", "return i+1", 1)},
		{"an else branch", strings.NewReplacer("\t\t\tcontinue\n\t\t}",
			"\t\t\tcontinue\n\t\t} else {\n\t\t\t_ = c\n\t\t}").Replace(delimiterSource)},
		{"a labeled continue", labeled},
		{"a fallback that indexes the input",
			strings.Replace(delimiterSource, "return len(data)", "return int(data[0])", 1)},
		{"a fallback that calls", strings.Replace(delimiterSource, "return len(data)",
			"return width(data)", 1) + "\nfunc width(data []byte) int { return len(data) }\n"},
		{"a shadowed len in the same file", shadowed},
		{"a shadowed byte", strings.Replace(delimiterSource, "package demo",
			"package demo\n\ntype byte = uint8", 1)},
		{"a named slice type", strings.NewReplacer("package demo", "package demo\n\ntype bytes []byte",
			"data []byte", "data bytes").Replace(delimiterSource)},
		{"a named result", strings.Replace(delimiterSource, ") int {", ") (end int) {", 1)},
		{"a method", strings.NewReplacer("package demo", "package demo\n\ntype box struct{}",
			"func TokenEnd(", "func (b box) TokenEnd(").Replace(delimiterSource)},
		{"a generic", strings.Replace(delimiterSource, "func TokenEnd(", "func TokenEnd[T any](", 1)},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			checkNoSearch(t, testCase.src)
		})
	}
}

// TestByteSetRangeGate checks the two certainty forms the gate admits for this strategy
// and refuses a record whose halves disagree.
func TestByteSetRangeGate(t *testing.T) {
	for _, testCase := range []struct {
		name        string
		src         string
		readsLength bool
	}{
		{"a len fallback", delimiterSource, true},
		{"a literal fallback", whitespaceSource, false},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			pair := *statedCases(t, testCase.src)
			if pair.Strategy != analysis.SearchByteSetRange || pair.LengthRead != testCase.readsLength {
				t.Fatalf("unexpected record: %+v", pair)
			}
			forged := map[string]func(*analysis.SearchCases){
				"an element size":    func(f *analysis.SearchCases) { f.Size.Definition = "n = len(data)" },
				"a mismatched input": func(f *analysis.SearchCases) { f.Size.Name = "values" },
				"a best that grows":  func(f *analysis.SearchCases) { f.Best.Expression = "1 + n" },
				"a worst that halves": func(f *analysis.SearchCases) {
					f.Worst.Growth = analysis.GrowthLogarithmic
				},
				"equal cases":   func(f *analysis.SearchCases) { f.Worst.Expression = f.Best.Expression },
				"a length read": func(f *analysis.SearchCases) { f.LengthRead = !f.LengthRead },
			}
			if testCase.readsLength {
				forged["no precondition"] = func(f *analysis.SearchCases) { f.Assumptions = nil }
				// Only a record that states the read can be told apart from the
				// strategy whose scan never makes one.
				forged["another strategy"] = func(f *analysis.SearchCases) { f.Strategy = analysis.SearchByteRange }
			} else {
				forged["a precondition"] = func(f *analysis.SearchCases) {
					f.Certainty = analysis.CertaintyConditional
					f.Assumptions = []string{scanLenPrecondition}
				}
			}
			for name, change := range forged {
				candidate := pair
				change(&candidate)
				if candidate.Valid() {
					t.Errorf("accepted forged %s", name)
				}
			}
		})
	}
}

// TestByteSetRangeReadsASibling covers the second pinned shape over a selection: the
// argument the scan ignores is a named struct another file declares, the order of the
// two files may not matter, and the neighbours keep the rules that proved them.
//
// The keyed skip form is the neighbour because it shares the skip shape with this rule
// and must stay on its own strategy, and the len fallback is here because the package
// scoping has to reach the precondition it states.
func TestByteSetRangeReadsASibling(t *testing.T) {
	const configuration = "type Config struct {\n\tQuoted bool\n\tRaw bool\n\tDepth int\n}\n"
	const scans = `
func NextToken(_ Config, data []byte) int {
	for i, c := range data {
		if c == ' ' || c == '\n' {
			continue
		}
		return i
	}
	return -1
}

func TokenEnd(data []byte) int {
	for i, c := range data {
		if c != 32 {
			continue
		}
		return i
	}
	return len(data)
}

func Skip(data []byte, key byte) int {
	for i, b := range data {
		if b != key {
			continue
		}
		return i
	}
	return -1
}
`
	alone := packageInput("scan.go", scans)
	src := string(alone.Data)
	isolated, err := analysis.Analyze(syntax.Discover([]source.Snapshot{alone})[0])
	if err != nil || !isolated.IllTyped {
		t.Fatalf("the scan needs its sibling to type check: %v", err)
	}
	// The sibling decides one declaration of this file and no other: the scan that
	// reads the unresolvable argument states nothing, and the two that do not read it
	// keep the cases their own rules prove.
	if cases := resultAt(t, isolated, src, "func NextToken(").Cases(); cases != nil {
		t.Errorf("an unresolvable argument still states cases: %+v", cases)
	}
	for _, anchor := range []string{"func TokenEnd(", "func Skip("} {
		if cases := resultAt(t, isolated, src, anchor).Cases(); cases == nil {
			t.Errorf("%s lost its cases in isolation:\n%s", anchor, dumpResults(isolated))
		}
	}

	files, set := syntax.DiscoverTogether([]source.Snapshot{
		packageInput("config.go", configuration), alone,
	})
	group := files
	for _, index := range []int{1, 0} {
		report := packageReports(t, group, set)[index]
		if report.IllTyped {
			t.Fatalf("invalid package fixture: %v", report.TypeErrors)
		}
		ignored := resultAt(t, report, src, "func NextToken(").Cases()
		if ignored == nil || ignored.Strategy != analysis.SearchByteSetRange ||
			ignored.Certainty != analysis.CertaintyEstablished || len(ignored.Assumptions) != 0 ||
			ignored.LengthRead {
			t.Errorf("the ignored argument cost its scan its cases: %+v", ignored)
		}
		length := resultAt(t, report, src, "func TokenEnd(").Cases()
		if length == nil || length.Strategy != analysis.SearchByteSetRange || !length.LengthRead ||
			len(length.Assumptions) != 1 ||
			!strings.Contains(length.Assumptions[0], "no file outside the checked set shadows the predeclared len") {
			t.Errorf("the package scope did not reach the len precondition: %+v", length)
		}
		keyed := resultAt(t, report, src, "func Skip(").Cases()
		if keyed == nil || keyed.Strategy != analysis.SearchByteRange ||
			keyed.Certainty != analysis.CertaintyEstablished {
			t.Errorf("the keyed skip form left its own rule: %+v", keyed)
		}
		slices.Reverse(group)
	}
}
