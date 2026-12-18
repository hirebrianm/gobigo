package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// bitsFile is the one-parameter signed recursion: the guard closes at zero and every
// other value is halved toward zero by the call's own argument.
const bitsFile = `package demo

// Bits counts the bits of n.
func Bits(n int) int {
	if n == 0 {
		return 0
	}
	return 1 + Bits(n/2)
}
`

// raiseFile is the two-parameter signed recursion: the exponent is halved and the one
// result the call hands back is squared, then scaled by the base when the exponent was
// odd. The base is never changed, so it is not part of the size.
const raiseFile = `package demo

// Raise returns base to the exponent.
func Raise(base, exponent int) int {
	if exponent == 0 {
		return 1
	}
	part := Raise(base, exponent/2)
	if exponent%2 == 0 {
		return part * part
	}
	return part * part * base
}
`

// signedCase is one accepted signed recursion, the size its bound is stated in, and the
// label the subtest runs under.
type signedCase struct {
	label      string
	src        string
	name       string
	symbol     string
	definition string
}

func TestSignedRecursionIsLogarithmicPerInvocation(t *testing.T) {
	owningParameter := strings.NewReplacer("Bits(n", "Bits(N", "n == 0", "N == 0", "n/2", "N/2").Replace(bitsFile)
	renamed := strings.NewReplacer("base", "factor", "exponent", "count", "part", "half").Replace(raiseFile)
	owningExponent := strings.ReplaceAll(raiseFile, "exponent", "N")
	cases := []signedCase{
		{label: "the one-parameter form", src: bitsFile, name: "Bits", symbol: "N",
			definition: "N = 1 + abs(n)"},
		{label: "a parameter that owns the symbol", src: owningParameter, name: "Bits", symbol: "M",
			definition: "M = 1 + abs(N)"},
		{label: "grouped parameters", src: raiseFile, name: "Raise", symbol: "N",
			definition: "N = 1 + abs(exponent)"},
		{label: "separate parameters", src: strings.Replace(raiseFile, "base, exponent int", "base int, exponent int", 1),
			name: "Raise", symbol: "N", definition: "N = 1 + abs(exponent)"},
		{label: "renamed parameters and local", src: renamed, name: "Raise", symbol: "N",
			definition: "N = 1 + abs(count)"},
		{label: "an exponent that owns the symbol", src: owningExponent, name: "Raise", symbol: "M",
			definition: "M = 1 + abs(N)"},
	}
	for _, testCase := range cases {
		t.Run(testCase.label, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			result := declarationOf(t, report, testCase.name)
			if report.IllTyped {
				t.Fatalf("the fixture is ill typed: %v", report.TypeErrors)
			}
			if !result.Time.Supported() {
				t.Fatalf("bound is unknown: %s", result.Reason)
			}
			if got := describeBound(result); got != "Θ(1 + log₂ "+testCase.symbol+")/established" {
				t.Errorf("bound = %s, want the established logarithmic bound", got)
			}
			if result.Time.Growth != analysis.GrowthLogarithmic {
				t.Errorf("growth = %v, want logarithmic", result.Time.Growth)
			}
			if dimension := result.Time.Dimension; dimension.Symbol != testCase.symbol ||
				dimension.Definition != testCase.definition {
				t.Errorf("dimension = %+v, want symbol %q and definition %q", dimension,
					testCase.symbol, testCase.definition)
			}
			if len(result.Time.Assumptions) != 0 || len(result.Time.Evidence) == 0 {
				t.Errorf("bound carries %d assumptions and %d evidence clauses",
					len(result.Time.Assumptions), len(result.Time.Evidence))
			}
			if !strings.Contains(result.Reason, "per invocation") {
				t.Errorf("reason does not state the scope:\n%s", result.Reason)
			}
			if !strings.Contains(result.Reason, testCase.definition) {
				t.Errorf("reason does not state the size:\n%s", result.Reason)
			}
			// The declaration states a space record of its own, so the foreign-fact
			// scan runs on a copy with that record cleared, and the original record is
			// checked separately for what it must state.
			bare := result
			bare.Space = nil
			if carriesAForeignFact(bare) {
				t.Errorf("the declaration carries a count the rule does not establish:\n%s", dumpResults(report))
			}
			if result.Space == nil || !result.Space.Supported() || result.Space.Stack == nil {
				t.Errorf("the declaration states no supported stack proof:\n%s", dumpResults(report))
			}
			// Nothing else in the report gains a stack measure or a logarithmic time.
			for _, other := range report.Results {
				if other.Kind == analysis.TargetFunction && other.Name == testCase.name {
					continue
				}
				if other.Space != nil || other.Time.Growth == analysis.GrowthLogarithmic {
					t.Errorf("result %s %q carries a stack measure or a logarithmic time "+
						"the rule does not establish:\n%s", other.Kind, other.Name, dumpResults(report))
				}
			}
		})
	}
}

func TestSignedRecursionStatesPeakLogicalStack(t *testing.T) {
	cases := []struct {
		src       string
		name      string
		parameter string
		symbol    string
	}{
		{src: bitsFile, name: "Bits", parameter: "n", symbol: "N"},
		{src: strings.ReplaceAll(raiseFile, "exponent", "N"), name: "Raise", parameter: "N", symbol: "M"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name+"/"+testCase.symbol, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			space := declarationOf(t, report, testCase.name).Space
			if space == nil {
				t.Fatalf("the declaration states no space:\n%s", dumpResults(report))
			}
			if !space.Supported() {
				t.Error("the space record is not supported")
			}
			if space.Stack == nil {
				t.Fatal("the record states no stack measure")
			}
			expression := "1 + log₂ " + testCase.symbol
			for name, measure := range map[string]analysis.Bound{
				"additional space": space.Additional,
				"stack space":      *space.Stack,
			} {
				if measure.Kind != analysis.Theta || measure.Expression != expression {
					t.Errorf("%s = %s(%s), want Θ(%s)", name, measure.Kind, measure.Expression, expression)
				}
				if measure.Growth != analysis.GrowthLogarithmic {
					t.Errorf("%s growth = %v, want logarithmic", name, measure.Growth)
				}
				if measure.Certainty != analysis.CertaintyEstablished {
					t.Errorf("%s certainty = %v, want established", name, measure.Certainty)
				}
				if len(measure.Assumptions) != 0 {
					t.Errorf("%s carries %d assumptions: %v", name, len(measure.Assumptions), measure.Assumptions)
				}
				want := analysis.Dimension{
					Name:       testCase.parameter,
					Symbol:     testCase.symbol,
					Definition: testCase.symbol + " = 1 + abs(" + testCase.parameter + ")",
				}
				if measure.Dimension.Symbol != testCase.symbol || measure.Dimension.Definition != want.Definition {
					t.Errorf("%s is stated in %+v, want %+v", name, measure.Dimension, want)
				}
				if measure.InnerDimension != (analysis.Dimension{}) {
					t.Errorf("%s states a second size: %+v", name, measure.InnerDimension)
				}
				if len(measure.Evidence) == 0 || !measure.Supported() {
					t.Errorf("%s is unsupported or carries no evidence", name)
				}
			}
			wantMeasure(t, "output space", space.Output)
			if space.Total != nil || space.CumulativeAllocation != nil {
				t.Errorf("the record states a total or a cumulative allocation: %v %v",
					space.Total, space.CumulativeAllocation)
			}
			if space.Scope != analysis.SpaceScope {
				t.Errorf("scope = %q, want %q", space.Scope, analysis.SpaceScope)
			}
			var evidence strings.Builder
			if !strings.Contains(strings.Join(space.Additional.Evidence, " "), "at zero") {
				t.Error("additional space omits the base case")
			}
			for _, entry := range space.Evidence {
				if strings.TrimSpace(entry) == "" {
					t.Error("the space evidence holds a blank entry")
				}
				evidence.WriteString(entry)
			}
			for _, fact := range []string{
				"retain fixed-width data while waiting",
				"finish constant work after the child returns",
				"the base frame has no child",
				"1 + ⌈log₂ " + testCase.symbol + "⌉",
				"including the base",
				"fixed size",
				"Θ(1 + log₂ " + testCase.symbol + ")",
				"output is Θ(1)",
				"predicts no physical stack bytes",
			} {
				if !strings.Contains(evidence.String(), fact) {
					t.Errorf("the space evidence does not state %q:\n%s", fact, evidence.String())
				}
			}
			// The size's own definition belongs to the record's size field.
			if strings.Contains(evidence.String(), testCase.symbol+" = 1 + abs(") {
				t.Errorf("the space evidence restates the size definition:\n%s", evidence.String())
			}
			if !slices.Equal(space.Evidence, space.Stack.Evidence) {
				t.Errorf("the record's evidence and the stack measure's evidence differ:\n%q\n%q",
					space.Evidence, space.Stack.Evidence)
			}
			// The bound and the stack measure name one size, and neither is derived
			// from the other.
			bound := declarationOf(t, report, testCase.name).Time
			if bound.Expression != space.Stack.Expression || bound.Dimension != space.Stack.Dimension {
				t.Errorf("the time bound and the stack measure name different sizes: %v and %v",
					bound.Dimension, space.Stack.Dimension)
			}
		})
	}
}

func TestSignedEvidenceOmitsStepSpecificClaims(t *testing.T) {
	cases := []struct{ src, name string }{
		{bitsFile, "Bits"},
		{raiseFile, "Raise"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			result := declarationOf(t, report, testCase.name)
			space := result.Space
			if space == nil || space.Stack == nil {
				t.Fatalf("the declaration states no stack proof:\n%s", dumpResults(report))
			}
			joined := strings.Join(result.Time.Evidence, "\n") + "\n" +
				strings.Join(space.Evidence, "\n") + "\n" + strings.Join(space.Additional.Evidence, "\n")
			for _, absent := range []string{
				"adds one after",
				"only a non-base frame waits",
				"at an input at or below one",
			} {
				if strings.Contains(joined, absent) {
					t.Errorf("the signed evidence carries a step-specific clause %q:\n%s", absent, joined)
				}
			}
			for _, present := range []string{
				"retain fixed-width data while waiting",
				"finish constant work after the child returns",
				"1 + ⌈log₂ N⌉", "at zero", "truncates toward zero", "minimum int", "absolute value",
			} {
				if !strings.Contains(joined, present) {
					t.Errorf("the signed evidence does not state %q:\n%s", present, joined)
				}
			}
		})
	}
}

// signedRefusal is one shape the rule must not lift, stated as a single difference from
// one of the two accepted fixtures, with any declaration the difference needs beside it.
// old2 and new2 carry the one further edit a case needs to keep the fixture well typed,
// such as a widened signature's matching recursive call; every case but the deliberately
// malformed calls must be legal Go, so a refusal is the shape alone.
type signedRefusal struct {
	from         string
	preamble     string
	old, new     string
	old2, new2   string
	wantIllTyped bool
}

func TestSignedRecursionRefusalsStayUnknown(t *testing.T) {
	cases := []signedRefusal{
		// A decrement can move negative inputs away from zero.
		{from: bitsFile, old: "n/2", new: "n-1"},
		{from: bitsFile, old: "n == 0", new: "n < 0"},
		{from: bitsFile, old: "n == 0", new: "n != 0"},
		{from: bitsFile, old: "if n == 0 {", new: "if n := n; n == 0 {"},
		{from: bitsFile, old: "return 0", new: "return 1"},
		{from: bitsFile, old: "return 0\n", new: "if n == 0 {\n\t\t\treturn 0\n\t\t}\n"},
		{from: bitsFile, old: "if n == 0 {", new: "total := n\n\t_ = total\n\tif n == 0 {"},
		{from: bitsFile, old: "return 1 + Bits(n/2)", new: "_ = n\n\treturn 1 + Bits(n/2)"},
		{from: bitsFile, old: "\t}\n\treturn 1 + Bits(n/2)", new: "\t} else {\n\t\treturn 1 + Bits(n/2)\n\t}"},
		{from: bitsFile, old: "n/2", new: "n/3"},
		{from: bitsFile, old: "n/2", new: "n>>1"},
		{from: bitsFile, old: "n/2", new: "n*2"},
		{from: bitsFile, old: "return 1 +", new: "return 2 +"},
		{from: bitsFile, old: "Bits(n/2)", new: "(Bits)(n/2)"},
		{from: bitsFile, old: "func Bits(n int) int", new: "func Bits(n, m int) int",
			old2: "Bits(n/2)", new2: "Bits(n/2, m)"},
		{from: bitsFile, old: ") int {", new: ") (v int) {"},
		{from: bitsFile, old: "func Bits(n int) int", new: "func Bits(n float64) float64"},
		{from: bitsFile, preamble: "type count int\n\n", old: "func Bits(n int) int",
			new: "func Bits(n count) count"},
		{from: bitsFile, preamble: "func Halve(n int) int {\n\treturn n / 2\n}\n\n",
			old: "Bits(n/2)", new: "Halve(n/2)"},
		{from: bitsFile, old: "Bits(n/2)", new: "Bits(n/2, n)", wantIllTyped: true},
		{from: raiseFile, old: "if exponent%2 == 0 {", new: "if _ = base; exponent%2 == 0 {"},
		{from: raiseFile, old: "exponent/2", new: "base/2"},
		{from: raiseFile, old: "exponent%2", new: "exponent%3"},
		{from: raiseFile, old: "exponent%2", new: "exponent/2"},
		{from: raiseFile, old: "return part * part * base", new: "return part * base * base"},
		{from: raiseFile, old: "return part * part * base", new: "return part * part * Raise(base, exponent/2)"},
		{from: raiseFile, old: "exponent == 0", new: "exponent == 1"},
		{from: raiseFile, old: "return 1\n", new: "return 0\n"},
		{from: raiseFile, old: "exponent/2", new: "exponent/3"},
		{from: raiseFile, old: "exponent/2", new: "exponent>>1"},
		{from: raiseFile, old: "exponent/2", new: "exponent*2"},
		{from: raiseFile, old: "exponent/2", new: "exponent>>2"},
		{from: raiseFile, old: "Raise(base, exponent/2)", new: "Raise(exponent, exponent/2)"},
		{from: raiseFile, preamble: "func Halve(a, b int) int {\n\treturn a\n}\n\n",
			old: "Raise(base, exponent/2)", new: "Halve(base, exponent/2)"},
		{from: raiseFile, old: "part := Raise(base, exponent/2)",
			new: "part, other := Raise(base, exponent/2), base\n\t_ = other"},
		{from: raiseFile, old: "part := Raise(base, exponent/2)",
			new: "part := Raise(base, exponent/2)\n\t_ = part"},
		{from: raiseFile, old: "exponent%2 == 0", new: "exponent%2 == 1"},
		{from: raiseFile, old: "exponent%2", new: "base%2"},
		{from: raiseFile, old: "exponent%2 == 0", new: "(exponent%2) == 0"},
		{from: raiseFile, old: "return part * part\n", new: "return base * base\n"},
		{from: raiseFile, old: "return part * part * base", new: "return part * (part * base)"},
		{from: raiseFile, old: "part * part * base", new: "part * part * exponent"},
		{from: raiseFile, old: "\t}\n\treturn part * part * base",
			new: "\t} else {\n\t\treturn part * part * base\n\t}"},
		{from: raiseFile, old: "base, exponent int", new: "exponent, base int"},
		{from: raiseFile, old: "exponent int)", new: "exponent, extra int)",
			old2: "Raise(base, exponent/2)", new2: "Raise(base, exponent/2, extra)"},
		{from: raiseFile, old: ") int {", new: ") (v int) {"},
		{from: raiseFile, old: "func Raise(base", new: "func Raise[T any](base", old2: "Raise(base, exponent/2)", new2: "Raise[T](base, exponent/2)"},
		{from: raiseFile, old: "base", new: "N"},
		{from: raiseFile, old: "part", new: "N"},
		{from: raiseFile, old: "Raise(base, exponent/2)", new: "Raise(base, exponent/2, base)", wantIllTyped: true},
	}
	for _, testCase := range cases {
		name := "Bits"
		if strings.Contains(testCase.from, "func Raise") {
			name = "Raise"
		}
		t.Run(name+": "+testCase.old+" → "+testCase.new, func(t *testing.T) {
			source := "package demo\n\n" + testCase.preamble + strings.Replace(testCase.from, "package demo\n\n", "", 1)
			if !strings.Contains(source, testCase.old) {
				t.Fatalf("the fixture does not contain %q:\n%s", testCase.old, source)
			}
			source = strings.ReplaceAll(source, testCase.old, testCase.new)
			if testCase.old2 != "" {
				if !strings.Contains(source, testCase.old2) {
					t.Fatalf("the fixture does not contain %q:\n%s", testCase.old2, source)
				}
				source = strings.ReplaceAll(source, testCase.old2, testCase.new2)
			}
			report, _ := analyzeSource(t, source)
			result := declarationOf(t, report, name)
			if result.Time.Supported() || result.Space != nil {
				t.Errorf("refused shape earned a bound: %s\n%s", describeBound(result), source)
			}
			if result.Reason == "" {
				t.Error("refused declaration carries no reason")
			}
			if report.IllTyped != testCase.wantIllTyped {
				t.Errorf("ill typed = %v, want %v, so the refusal is not the shape alone\n%v",
					report.IllTyped, testCase.wantIllTyped, report.TypeErrors)
			}
		})
	}
}

func TestSignedSizeIsDistinctFromTheClampedSize(t *testing.T) {
	signedReport, _ := analyzeSource(t, bitsFile)
	clampedReport, _ := analyzeSource(t, recursionFixture)
	signedBound := declarationOf(t, signedReport, "Bits").Time
	clampedBound := declarationOf(t, clampedReport, "Depth").Time
	signedSize, clampedSize := signedBound.Dimension, clampedBound.Dimension
	if signedSize == clampedSize {
		t.Fatalf("both families state the same size: %+v", signedSize)
	}
	for _, testCase := range []struct {
		label   string
		bound   analysis.Bound
		size    analysis.Dimension
		matches bool
	}{
		{"the signed pair", signedBound, signedSize, true},
		{"the clamped pair", clampedBound, clampedSize, true},
		{"a signed bound over a clamped size", signedBound, clampedSize, false},
		{"a clamped bound over a signed size", clampedBound, signedSize, false},
	} {
		t.Run(testCase.label, func(t *testing.T) {
			if got := analysis.StackTimeMatches(testCase.bound, testCase.size); got != testCase.matches {
				t.Errorf("StackTimeMatches = %v, want %v", got, testCase.matches)
			}
		})
	}
}

func TestSignedSpaceRefusesMalformedRecords(t *testing.T) {
	forged := func(symbol string) analysis.Space {
		record := coherentRecursionSpace(symbol)
		dimension := analysis.Dimension{
			Name:       "n",
			Symbol:     symbol,
			Definition: symbol + " = 1 + abs(n)",
		}
		record.Additional.Dimension, record.Stack.Dimension = dimension, dimension
		return record
	}
	coherent := forged("N")
	if !coherent.Supported() {
		t.Fatal("the coherent signed record reads as unsupported, so the cases below prove nothing")
	}
	cases := []struct {
		name    string
		corrupt func(*analysis.Space)
	}{
		{"missing stack", func(s *analysis.Space) { s.Stack = nil }},
		{"an unclamped definition", func(s *analysis.Space) {
			s.Additional.Dimension.Definition, s.Stack.Dimension.Definition = "N = n", "N = n"
		}},
		{"a definition that defines a number", func(s *analysis.Space) {
			dimension := analysis.Dimension{Name: "n", Symbol: "N", Definition: "0 = 1 + abs(n)"}
			s.Additional.Dimension, s.Stack.Dimension = dimension, dimension
		}},
		{"a symbol that collides with the parameter", func(s *analysis.Space) {
			dimension := analysis.Dimension{Name: "N", Symbol: "N", Definition: "N = 1 + abs(N)"}
			s.Additional.Dimension, s.Stack.Dimension = dimension, dimension
		}},
		{"a blank parameter", func(s *analysis.Space) {
			dimension := analysis.Dimension{Name: "_", Symbol: "N", Definition: "N = 1 + abs(_)"}
			s.Additional.Dimension, s.Stack.Dimension = dimension, dimension
		}},
		{"a keyword parameter", func(s *analysis.Space) {
			dimension := analysis.Dimension{Name: "for", Symbol: "N", Definition: "N = 1 + abs(for)"}
			s.Additional.Dimension, s.Stack.Dimension = dimension, dimension
		}},
		{"stack over another symbol", func(s *analysis.Space) {
			s.Stack.Dimension.Symbol = "n"
			s.Stack.Expression = "1 + log₂ n"
		}},
		{"stack expression disagrees", func(s *analysis.Space) { s.Stack.Expression = "⌈log₂ N⌉" }},
		{"stack carries an inner size", func(s *analysis.Space) {
			s.Stack.InnerDimension = analysis.Dimension{Name: "m", Symbol: "m"}
		}},
		{"stack conditional", func(s *analysis.Space) {
			s.Stack.Certainty, s.Stack.Assumptions = analysis.CertaintyConditional, []string{"fixed"}
		}},
		{"stack is an upper bound", func(s *analysis.Space) { s.Stack.Kind = analysis.BigO }},
		{"stack carries no evidence", func(s *analysis.Space) { s.Stack.Evidence = nil }},
		{"additional carries a total", func(s *analysis.Space) { s.Total = &s.Additional }},
		{"output is not constant", func(s *analysis.Space) { s.Output.Growth = analysis.GrowthLinear }},
		{"no joint evidence", func(s *analysis.Space) { s.Evidence = nil }},
		{"foreign scope", func(s *analysis.Space) { s.Scope = "one execution of this statement" }},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			record := forged("N")
			testCase.corrupt(&record)
			if record.Supported() {
				t.Error("the record reads as supported, want it refused")
			}
		})
	}
}
