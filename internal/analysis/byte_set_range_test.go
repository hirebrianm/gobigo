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

// TestByteSetRangeReadsASibling covers the pinned shapes over a selection: the
// argument the scan ignores is a named struct another file declares, the order of the
// two files may not matter, and the neighbours keep the rules that proved them.
//
// The keyed skip form is the neighbour because it shares the skip shape with this rule
// and must stay on its own strategy, the len fallback is here because the package
// scoping has to reach the precondition it states, and the reverse scan is here because
// it shares the proof entry, must stay conditional on the len its own header reads and
// keep the package restatement of that precondition.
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

func TokenStart(data []byte) int {
	for i := len(data) - 1; i >= 0; i-- {
		c := data[i]
		if c != '!' && c != 10 {
			continue
		}
		return i
	}
	return -1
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
	// reads the unresolvable argument states nothing, and the others keep the cases
	// their own rules prove.
	if cases := resultAt(t, isolated, src, "func NextToken(").Cases(); cases != nil {
		t.Errorf("an unresolvable argument still states cases: %+v", cases)
	}
	for _, anchor := range []string{"func TokenEnd(", "func TokenStart(", "func Skip("} {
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
		// The reverse scan shares the proof entry and the len precondition, restated
		// for the checked set, and records no length read of its own.
		reverse := resultAt(t, report, src, "func TokenStart(").Cases()
		if reverse == nil || reverse.Strategy != analysis.SearchByteSetReverse ||
			reverse.Certainty != analysis.CertaintyConditional || reverse.LengthRead ||
			len(reverse.Assumptions) != 1 ||
			!strings.Contains(reverse.Assumptions[0], "no file outside the checked set shadows the predeclared len") {
			t.Errorf("the package scope did not reach the reverse precondition: %+v", reverse)
		}
		keyed := resultAt(t, report, src, "func Skip(").Cases()
		if keyed == nil || keyed.Strategy != analysis.SearchByteRange ||
			keyed.Certainty != analysis.CertaintyEstablished {
			t.Errorf("the keyed skip form left its own rule: %+v", keyed)
		}
		slices.Reverse(group)
	}
}

// reverseSource is the reverse indexed shape: the header counts the bytes down from the
// built-in length minus one, a fresh byte read feeds the guard, the guard steps over a
// fixed set of them and the scan hands back the rightmost index it does not name.
const reverseSource = `package demo

func TokenStart(data []byte) int {
	for i := len(data) - 1; i >= 0; i-- {
		c := data[i]
		if c != '!' && c != 10 {
			continue
		}
		return i
	}
	return -1
}
`

// reverseSwappedSource spells the same shape the other way round: the guard's own
// condition is a disjunction of equalities with the literal on the left, and the header
// admits its guard with 0 <= i and steps with an explicit subtraction. These are the
// alternate spellings one premise each admits, so they vary together here and the near
// misses vary the premise alone.
const reverseSwappedSource = `package demo

func TrimEnd(data []byte) int {
	for i := len(data) - 1; 0 <= i; i -= 1 {
		c := data[i]
		if ' ' == c || '\t' == c {
			continue
		}
		return i
	}
	return -1
}
`

// reverseInputNamedNSource spends the first free size symbol on the input itself, so the
// size moves to the next one the way it does for every other rule.
const reverseInputNamedNSource = `package demo

func TokenStart(n []byte) int {
	for i := len(n) - 1; i >= 0; i-- {
		c := n[i]
		if c != '!' && c != 10 {
			continue
		}
		return i
	}
	return -1
}
`

// reverseDeclarationReason is the reason the declaration reports beside its two cases,
// which names neither certainty: the header reads the built-in len, so both are
// conditional and one reason is printed beside them.
const reverseDeclarationReason = "the rightmost byte the guard admits can stop the scan early, " +
	"so no single tight bound covers every input"

// TestByteSetReverseStatesItsTwoCases covers the reverse indexed shape over both guard
// spellings and both literal kinds, and over an input that spends the first free size
// symbol itself.
//
// Reasoning: the guard partitions the 256 byte values and both halves are reachable, and
// the countdown visits every position from the last one down to zero exactly once, so at
// every positive length one input ends the scan in the first step and another runs it to
// the closing return. A nil or empty input takes no step at all. The header reads the
// built-in len, so both cases stay conditional on that one name, the pair records no
// length read of its own, and it states no single time, no statement counts and no
// storage.
func TestByteSetReverseStatesItsTwoCases(t *testing.T) {
	for _, testCase := range []struct{ name, src, input, symbol string }{
		{"a conjunction of delimiters", reverseSource, "data", "n"},
		{"a disjunction with the literal on the left", reverseSwappedSource, "data", "n"},
		{"an input that takes the symbol", reverseInputNamedNSource, "n", "m"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			if report.IllTyped {
				t.Fatalf("the fixture does not type check:\n%v", report.TypeErrors)
			}
			result := resultAt(t, report, testCase.src, "func ")
			pair := result.Cases()
			if pair == nil || pair != result.Search || result.Time.Supported() ||
				pair.Strategy != analysis.SearchByteSetReverse || pair.LengthRead {
				t.Fatalf("unexpected result:\n%s", dumpResults(report))
			}
			size := analysis.Dimension{Name: testCase.input, Symbol: testCase.symbol,
				Definition: testCase.symbol + " = len(" + testCase.input + ") in bytes"}
			if pair.Size != size || pair.Best.Expression != "1" || pair.Best.Growth != analysis.GrowthConstant ||
				pair.Worst.Expression != "1 + "+testCase.symbol || pair.Worst.Growth != analysis.GrowthLinear {
				t.Errorf("unexpected cases: %+v", pair)
			}
			// The header reads the built-in len, so the pair is conditional on the one
			// named precondition in both fixtures, and no clause of it may claim more.
			if pair.Certainty != analysis.CertaintyConditional || len(pair.Assumptions) != 1 ||
				pair.Assumptions[0] != scanLenPrecondition {
				t.Errorf("the len read is not conditional on the one named precondition: %+v", pair)
			}
			if result.Reason != reverseDeclarationReason {
				t.Errorf("the reason states more than the two cases:\n%s", dumpResults(report))
			}
			checkByteSetReverseEvidence(t, pair, testCase.input, testCase.symbol)
			// Neither a pair nor a count rides along on any other target of this
			// declaration, and the declaration states no storage of its own: the two
			// cases qualify an unknown single time and nothing else.
			for _, child := range report.Results {
				if child.Target == result.Target {
					continue
				}
				if child.Search != nil || child.FirstMatchWork() != nil {
					t.Errorf("the pair or a count leaked to a %s: %s", child.Kind, dumpResults(report))
				}
			}
			if result.Space != nil {
				t.Errorf("the scan states storage: %+v", result.Space)
			}
		})
	}
}

// checkByteSetReverseEvidence reads the two cases' clauses and checks the facts the pair
// owes: a witness at the last position and at the first one for each family, the
// countdown that names the starting position minus one, the constant work of one step,
// no comparison count, no clause that names one of the guard's own literals, and the
// len read the header makes named as the predeclared name rather than settled.
func checkByteSetReverseEvidence(t *testing.T, pair *analysis.SearchCases, input, symbol string) {
	t.Helper()
	best := strings.Join(pair.Best.Evidence, " ")
	worst := strings.Join(pair.Worst.Evidence, " ")
	for _, want := range []string{"fixed setup", "last byte", "first step", "runs no step at all",
		"closing return"} {
		if !strings.Contains(best, want) {
			t.Errorf("the best case lacks %q: %q", want, pair.Best.Evidence)
		}
	}
	// An empty input still runs the closing return, so no clause may call the last
	// position hit the only setup an input pays or rank one input below another.
	if strings.Contains(best, "cheaper") {
		t.Errorf("the best case ranks one input below another: %q", pair.Best.Evidence)
	}
	for _, want := range []string{"skipped bytes", "first position", "one step per position",
		"exactly " + symbol + " steps", "no exact comparison count"} {
		if !strings.Contains(worst, want) {
			t.Errorf("the worst case lacks %q: %q", want, pair.Worst.Evidence)
		}
	}
	// The countdown states its own start with the subtraction included, so the
	// exhaustion claim cannot read as starting at the bare length.
	if !strings.Contains(worst, "the predeclared len("+input+") - 1") {
		t.Errorf("the countdown does not name the predeclared len start minus one: %q", pair.Worst.Evidence)
	}
	for _, literal := range []string{"33", "10", "'!'", "' '", "'\\t'"} {
		if strings.Contains(best+worst, literal) {
			t.Errorf("the evidence names one of the guard's literals %q", literal)
		}
	}
	if !strings.Contains(pair.Best.Reason, "first step") ||
		!strings.Contains(pair.Worst.Reason, "full scan") {
		t.Errorf("unexpected reasons: %q and %q", pair.Best.Reason, pair.Worst.Reason)
	}
}

// TestByteSetReverseRefusesNearMisses changes one premise of a verified control at a
// time.
//
// Every fixture parses and type checks, so each refusal names a premise this rule claims
// and not a defect in the source: the header's own premises (an offset, the bare length,
// an invalid step, another object), the shared guard partition witnessed on this
// direction, the body shape at the fresh-read call site, the literal-only fallback, a
// shadowed len, and the exact signature the header's length read cites, including a
// formal that shadows len in either position. No well-typed fixture can spell a
// shadowed int result: a package alias named int either refers to itself, which the
// checker refuses as recursive, or resolves to storage that is no longer int, which
// the shared result check already refuses.
//
// The declaration shapes the shared gates already refuse on the range side — a shadowed
// byte, a named slice type, a method, a generic, a labeled continue, an else branch and
// a second statement inside the guard — are not repeated here, because this direction
// reaches them through the same code, as do the growth and certainty forgeries the
// range gate checks over the same Valid. An unsigned index is not among them either,
// because no well-typed fixture can spell one: the scan hands the index back as the
// plain int result, so the checker has already fixed the index as signed storage, and
// the rule checks that signedness beside the shared header.
func TestByteSetReverseRefusesNearMisses(t *testing.T) {
	guard := "c != '!' && c != 10"
	// The guard reads the input at the index instead of the freshly declared byte, so
	// the body holds no fresh read at all.
	inline := strings.Replace(reverseSource, "c := data[i]\n\t\tif "+guard,
		"if data[i] != '!' && data[i] != 10", 1)
	stored := strings.Replace(reverseSource, "\t\tif "+guard, "\t\tdata[i] = c\n\t\tif "+guard, 1)
	matchInside := strings.Replace(reverseSource, "\t\tif "+guard+" {\n\t\t\tcontinue\n\t\t}\n\t\treturn i",
		"\t\tif c == '!' || c == 10 {\n\t\t\treturn i\n\t\t}", 1)
	// The guard decides the byte of another slice, so the fresh read is not this
	// parameter's byte.
	otherSlice := strings.NewReplacer("package demo", "package demo\n\nvar others []byte",
		"c := data[i]", "c := others[i]").Replace(reverseSource)
	headerObject := strings.NewReplacer("package demo", "package demo\n\nvar others []byte",
		"len(data) - 1", "len(others) - 1").Replace(reverseSource)
	// The signature variants each change the one field the header's length read cites.
	renamed := func(parameters string) string {
		return strings.Replace(reverseSource, "func TokenStart(data []byte) int {",
			"func TokenStart("+parameters+") int {", 1)
	}
	for _, testCase := range []struct{ name, src string }{
		{"an offset below the last position",
			strings.Replace(reverseSource, "len(data) - 1", "len(data) - 2", 1)},
		{"the bare length as the start", strings.Replace(reverseSource, "len(data) - 1", "len(data)", 1)},
		{"an invalid step", strings.Replace(reverseSource, "i--", "i -= 2", 1)},
		{"the header counts another slice", headerObject},
		{"a universal guard", strings.Replace(reverseSource, guard, "c == '!' || c != '!'", 1)},
		{"the guard reads the input at the index", inline},
		{"the guard decides another slice's byte", otherSlice},
		{"a store into the input inside the loop", stored},
		{"a match inside the guard", matchInside},
		{"a fallback that reads the length", strings.Replace(reverseSource, "return -1", "return len(data)", 1)},
		{"a shadowed len in the same file", reverseSource + "\nfunc len(data []byte) int { return 0 }\n"},
		{"a blank declaration name", strings.Replace(reverseSource, "func TokenStart(", "func _(", 1)},
		{"a second name in the one field", renamed("data, _ []byte")},
		{"an unused parameter beside the scan", renamed("done func([]byte) int, data []byte")},
		{"a second byte slice parameter", renamed("data []byte, others []byte")},
		{"a formal that shadows len, before the input", renamed("len func([]byte) int, data []byte")},
		{"a formal that shadows len, after the input", renamed("data []byte, len func([]byte) int")},
		{"a named result", strings.Replace(reverseSource, ") int {", ") (start int) {", 1)},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			checkNoSearch(t, testCase.src)
		})
	}
}

// TestByteSetReverseGate checks what the gate admits for this strategy: the conditional
// family with the one named precondition, and no record that records a length read,
// claims more certainty than the header's built-in read supports, states another
// precondition, borrows the range's own strategy or drops the byte unit from the
// size. The element-size forgery is this strategy's own: Valid's byte-unit check
// names each strategy itself, so the range gate's copy of the same forgery proves
// the range direction and not that this one demands the unit too.
func TestByteSetReverseGate(t *testing.T) {
	pair := *statedCases(t, reverseSource)
	if pair.Strategy != analysis.SearchByteSetReverse || pair.LengthRead {
		t.Fatalf("unexpected record: %+v", pair)
	}
	forged := map[string]func(*analysis.SearchCases){
		"an element size": func(f *analysis.SearchCases) { f.Size.Definition = "n = len(data)" },
		"a length read":   func(f *analysis.SearchCases) { f.LengthRead = true },
		"no precondition": func(f *analysis.SearchCases) { f.Certainty = analysis.CertaintyEstablished; f.Assumptions = nil },
		"an unrelated precondition": func(f *analysis.SearchCases) {
			f.Assumptions = []string{"an unrelated precondition"}
		},
		"a second precondition": func(f *analysis.SearchCases) {
			f.Assumptions = append(f.Assumptions, scanLenPrecondition)
		},
		"the range strategy": func(f *analysis.SearchCases) { f.Strategy = analysis.SearchByteSetRange },
	}
	for name, change := range forged {
		candidate := pair
		change(&candidate)
		if candidate.Valid() {
			t.Errorf("accepted forged %s", name)
		}
	}
}

// TestByteSetReverseRefusesSiblingLen covers the shadow the conditional precondition
// names, inside the checked set itself: a sibling file declares its own len over the
// same parameter spelling, which is a legal declaration, so the package type checks
// and the header's length read denotes that function rather than the built-in. The
// scan then states nothing, and the order of the two files may not matter.
func TestByteSetReverseRefusesSiblingLen(t *testing.T) {
	scan := packageInput("scan.go", strings.TrimPrefix(reverseSource, "package demo\n\n"))
	shadow := packageInput("shadow.go", "func len(data []byte) int { return 99 }")
	files, set := syntax.DiscoverTogether([]source.Snapshot{scan, shadow})
	group := files
	for _, index := range []int{0, 1} {
		report := packageReports(t, group, set)[index]
		if report.IllTyped {
			t.Fatalf("the sibling declaration is legal, so the package must type check:\n%v", report.TypeErrors)
		}
		for _, result := range report.Results {
			if result.Search != nil {
				t.Errorf("the shadowed len left the cases on a %s:\n%s", result.Kind, dumpResults(report))
			}
		}
		slices.Reverse(group)
	}
}
