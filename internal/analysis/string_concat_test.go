package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// stringConcatFile holds one positive fixture per supported shape, each on one
// line so the shape it pins is readable at a glance. The parameter names n and
// m pin the symbol the byte-length dimension picks when the parameter owns the
// first choice, the literals pin the unicode, empty, escaped and constant
// parts the rule admits, and the two repeated functions pin the source-fixed
// repeats the rule admits, with and without a fixed part.
const stringConcatFile = `package demo

const open = "["
const shut string = "]"
type Alias = string
const aliasPart Alias = "("

func Quote(s string) string { return "[" + s + "]" }
func Mark(s string) string { return s + "!" }
func OwnsN(n string) string { return "[" + n + "]" }
func OwnsM(m string) string { return "[" + m + "]" }
func Unicode(s string) string { return "→" + s + "界" }
func Escaped(s string) string { return "\n" + s + "\t\"" }
func EmptyPart(s string) string { return "" + s + "" + "!" }
func ConstPart(s string) string { return open + s + shut }
func AliasPart(s string) string { return aliasPart + s }
func ParenLeft(s string) string { return ("[" + (s)) + "]" }
func ParenRight(s string) string { return "[" + ((s + "!")) }
func Deep(s string) string { return "[" + s + "]" + "?" + "!" }
func Repeated(s string) string { return s + s + "!" }
func RepeatOnly(s string) string { return s + s }
`

// TestStringConcatIsLinearInBothScopes checks the supported shapes in both
// scopes the rule records: the declaration and its sole return each report the
// inclusive conditional Θ(1 + symbol) bound over the parameter's byte length,
// with the dimension the QA byte-length check admits. Every fixture is
// type-checked before its bound is asserted, and no result claims space, cases,
// trip counts or any other foreign fact. The two repeated returns anchor on
// source text no other fixture line contains, so each anchor resolves to its
// own return even where one return is a prefix of another.
func TestStringConcatIsLinearInBothScopes(t *testing.T) {
	report, _ := analyzeSource(t, stringConcatFile)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	for _, tc := range []struct{ name, parameter, symbol, closing string }{
		{"Quote", "s", "n", `return "[" + s + "]"`},
		{"Mark", "s", "n", `return s + "!"`},
		{"OwnsN", "n", "m", `return "[" + n + "]"`},
		{"OwnsM", "m", "n", `return "[" + m + "]"`},
		{"Unicode", "s", "n", `return "→" + s + "界"`},
		{"Escaped", "s", "n", `return "\n" + s + "\t\""`},
		{"EmptyPart", "s", "n", `return "" + s + "" + "!"`},
		{"ConstPart", "s", "n", "return open + s + shut"},
		{"AliasPart", "s", "n", "return aliasPart + s"},
		{"ParenLeft", "s", "n", `return ("[" + (s)) + "]"`},
		{"ParenRight", "s", "n", `return "[" + ((s + "!"))`},
		{"Deep", "s", "n", `return "[" + s + "]" + "?" + "!"`},
		{"Repeated", "s", "n", `return s + s + "!"`},
		{"RepeatOnly", "s", "n", "return s + s }"},
	} {
		want := "Θ(1 + " + tc.symbol + ")/conditional"
		dim := analysis.Dimension{Name: tc.parameter, Symbol: tc.symbol,
			Definition: tc.symbol + " = len(" + tc.parameter + ") in bytes"}
		declaration := declarationOf(t, report, tc.name)
		closing := wantResult(t, report, stringConcatFile, analysis.TargetStatement, tc.closing)
		for _, result := range []analysis.Result{declaration, closing} {
			if got := describeBound(result); got != want {
				t.Errorf("%s: bound = %s, want %s\n  reason: %s", tc.name, got, want, result.Reason)
				continue
			}
			if result.Time.Growth != analysis.GrowthLinear || result.Time.Dimension != dim {
				t.Errorf("%s: growth or dimension = %v %+v, want linear %+v",
					tc.name, result.Time.Growth, result.Time.Dimension, dim)
			}
			assumptions := strings.Join(result.Time.Assumptions, " | ")
			if len(result.Time.Assumptions) != 2 ||
				!strings.Contains(assumptions, "completes successfully") ||
				!strings.Contains(assumptions, "byte-copy cost model") {
				t.Errorf("%s: assumptions do not pair the build with the cost model: %v",
					tc.name, result.Time.Assumptions)
			}
			if len(result.Time.Evidence) == 0 {
				t.Errorf("%s: supported bound carries no evidence", tc.name)
			}
			if result.Space != nil || carriesAForeignFact(result) {
				t.Errorf("%s: unexpected space or foreign facts", tc.name)
			}
			proof := result.Reason + " " + strings.Join(result.Time.Evidence, " ")
			for _, phrase := range []string{"source-fixed", "byte-copy", "matched from below", "empty input still pays"} {
				if !strings.Contains(proof, phrase) {
					t.Errorf("%s: the proof lacks %q:\n%s", tc.name, phrase, proof)
				}
			}
		}
		if len(declaration.Time.Assumptions) == 2 && len(closing.Time.Assumptions) == 2 &&
			&declaration.Time.Assumptions[0] == &closing.Time.Assumptions[0] {
			t.Errorf("%s: declaration and return share the assumption slice", tc.name)
		}
		if len(declaration.Time.Evidence) > 0 && len(closing.Time.Evidence) > 0 &&
			&declaration.Time.Evidence[0] == &closing.Time.Evidence[0] {
			t.Errorf("%s: declaration and return share the evidence slice", tc.name)
		}
	}
}

// TestStringConcatLeavesExpressionsUnknown pins that the rule adds no bound of
// its own to the + tree: the only supported results in the proved fixture are
// each function's declaration and its sole return, so no expression inside a
// proved tree is classified as a repeated data-dependent concatenation.
func TestStringConcatLeavesExpressionsUnknown(t *testing.T) {
	report, _ := analyzeSource(t, stringConcatFile)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	// The supported targets are exactly the fixture's declarations and its
	// fourteen sole returns. Each fixture function owns one line, so a
	// supported statement must sit on a supported declaration's line. An
	// expression inside a proved tree, when the report carries one, keeps the
	// ordinary rules' unknown outcome and is never a supported target here.
	fixtures := map[string]bool{
		"Quote": true, "Mark": true, "OwnsN": true, "OwnsM": true, "Unicode": true,
		"Escaped": true, "EmptyPart": true, "ConstPart": true, "AliasPart": true,
		"ParenLeft": true, "ParenRight": true, "Deep": true,
		"Repeated": true, "RepeatOnly": true,
	}
	declared := map[int]string{}
	returns := 0
	for _, result := range report.Results {
		if !result.Time.Supported() {
			continue
		}
		line := result.Target.Range.Start.Line
		switch result.Kind {
		case analysis.TargetFunction:
			if !fixtures[result.Name] {
				t.Errorf("line %d: supported declaration %q is not one of the fixtures", line, result.Name)
			}
			declared[line] = result.Name
		case analysis.TargetStatement:
			if _, ok := declared[line]; !ok {
				t.Errorf("line %d: a supported statement is not the sole return of a fixture declaration", line)
			}
			returns++
		default:
			t.Errorf("line %d: %v reports %s, want unknown\n  reason: %s",
				line, result.Kind, describeBound(result), result.Reason)
		}
	}
	if len(declared) != len(fixtures) || returns != len(fixtures) {
		t.Errorf("supported targets: %d declarations and %d returns, want %d of each",
			len(declared), returns, len(fixtures))
	}
}

// Group repeats n across nested joins with an empty constant. Both targets
// must use m for the byte length and account for intermediate copies.
// A mutable operand or a slice expression prevents the proof; the two-input
// repeat now proves under the pair rule in TestStringConcatPairJoinsBothInputs.
func TestStringConcatRepeatedBoundaries(t *testing.T) {
	const repeatedFile = `package demo

const empty = ""

var dynamic string

func Group(n string) string { return (n + empty) + (n + n) }
func Extra(s string) string { return s + s + dynamic }
func Slice(s string) string { return s + s[:] + s }
`
	report, _ := analyzeSource(t, repeatedFile)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	dim := analysis.Dimension{Name: "n", Symbol: "m", Definition: "m = len(n) in bytes"}
	declaration := declarationOf(t, report, "Group")
	closing := wantResult(t, report, repeatedFile, analysis.TargetStatement,
		"return (n + empty) + (n + n)")
	for _, result := range []analysis.Result{declaration, closing} {
		if got := describeBound(result); got != "Θ(1 + m)/conditional" {
			t.Errorf("Group: bound = %s, want Θ(1 + m)/conditional\n  reason: %s",
				got, result.Reason)
			continue
		}
		if result.Time.Growth != analysis.GrowthLinear || result.Time.Dimension != dim {
			t.Errorf("Group: growth or dimension = %v %+v, want linear %+v",
				result.Time.Growth, result.Time.Dimension, dim)
		}
		assumptions := strings.Join(result.Time.Assumptions, " | ")
		if len(result.Time.Assumptions) != 2 ||
			!strings.Contains(assumptions, "completes successfully") ||
			!strings.Contains(assumptions, "byte-copy cost model") {
			t.Errorf("Group: assumptions do not pair the build with the cost model: %v",
				result.Time.Assumptions)
		}
		if result.Space != nil || carriesAForeignFact(result) {
			t.Errorf("Group: unexpected space or foreign facts")
		}
		proof := result.Reason + " " + strings.Join(result.Time.Evidence, " ")
		for _, phrase := range []string{"source-fixed", "byte-copy", "matched from below",
			"empty input still pays", "at least two", "zero or more fixed bytes",
			"enclosing join"} {
			if !strings.Contains(proof, phrase) {
				t.Errorf("Group: the proof lacks %q:\n%s", phrase, proof)
			}
		}
		if strings.Contains(proof, "positive source-fixed number of bytes") {
			t.Errorf("Group: the proof claims a positive constant part for a repeat:\n%s", proof)
		}
	}
	for _, name := range []string{"Extra", "Slice"} {
		result := declarationOf(t, report, name)
		if got := describeBound(result); got != boundUnknown {
			t.Errorf("%s: declaration reports %s, want it to stay unknown\n  reason: %s",
				name, got, result.Reason)
		}
	}
}

// TestStringConcatPairJoinsBothInputs covers the two-input form: a declaration
// that joins exactly two named string parameters, each held by the + tree at
// least once, proves a conditional Θ(1 + first + second) over both byte lengths
// in parameter order, on the declaration and its sole return. The symbols are
// the pair NestedSymbols picks for the two parameter names, in declaration
// order: Join owns n and m, so it proves over p and q, while Separate and
// Dynamic take n and m. Dynamic is the two-input repeat moved here from the
// repeated-boundary test: one input joined twice still proves over both byte
// lengths, and a bare sum of the two inputs needs no fixed part at all, which
// TestStringWorkIsConservative pins.
//
// The refusals keep the admitted signature and change one part at a time: a
// call, a conversion, a mutable variable, a third input and a named result are
// each refused, and an input the tree never holds is refused by the tree
// (Second and TwoParams pin that in TestStringConcatRefusalsStayUnknown).
// Every refusal is asserted by name, so the supported fixtures in the same
// report are never claimed unknown, and each admitted + expression keeps the
// ordinary rules' unknown outcome: the rule adds no bound of its own to a tree.
func TestStringConcatPairJoinsBothInputs(t *testing.T) {
	const pairFile = `package demo

var held = "!"

func Join(n, m string) string { return m + "." + n }
func Separate(p string, q string) string { return p + "." + q }
func Dynamic(s, t string) string { return s+t+s }

func Called(s, t string) string { return s + t + Wrap(s) }
func Converted(s, t string) string { return s + t + string(rune(65)) }
func Mutable(s, t string) string { return s + t + held }
func Three(s, t, u string) string { return s + "." + t }
func NamedResult(s, t string) (out string) { return s + "." + t }

func Wrap(s string) string { return "[" + s + "]" }
`
	report, _ := analyzeSource(t, pairFile)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	for _, tc := range []struct{ name, first, second, firstSymbol, secondSymbol, closing string }{
		{"Join", "n", "m", "p", "q", `return m + "." + n`},
		{"Separate", "p", "q", "n", "m", `return p + "." + q`},
		{"Dynamic", "s", "t", "n", "m", "return s+t+s"},
	} {
		first := analysis.Dimension{Name: tc.first, Symbol: tc.firstSymbol,
			Definition: tc.firstSymbol + " = len(" + tc.first + ") in bytes"}
		second := analysis.Dimension{Name: tc.second, Symbol: tc.secondSymbol,
			Definition: tc.secondSymbol + " = len(" + tc.second + ") in bytes"}
		declaration := declarationOf(t, report, tc.name)
		closing := wantResult(t, report, pairFile, analysis.TargetStatement, tc.closing)
		for _, result := range []analysis.Result{declaration, closing} {
			want := "Θ(1 + " + tc.firstSymbol + " + " + tc.secondSymbol + ")/conditional"
			if got := describeBound(result); got != want {
				t.Errorf("%s: bound = %s, want %s\n  reason: %s", tc.name, got, want, result.Reason)
				continue
			}
			if result.Time.Growth != analysis.GrowthSequentialRanges ||
				result.Time.Dimension != first || result.Time.InnerDimension != second {
				t.Errorf("%s: growth or dimensions = %v %+v %+v, want sequential %+v %+v",
					tc.name, result.Time.Growth, result.Time.Dimension, result.Time.InnerDimension,
					first, second)
			}
			assumptions := strings.Join(result.Time.Assumptions, " | ")
			if len(result.Time.Assumptions) != 3 ||
				!strings.Contains(assumptions, "completes successfully") ||
				!strings.Contains(assumptions, "byte-copy cost model") ||
				!strings.Contains(assumptions, "materializes the full result") {
				t.Errorf("%s: assumptions do not pair the build with the cost model and the full copy: %v",
					tc.name, result.Time.Assumptions)
			}
			if result.Space != nil || carriesAForeignFact(result) {
				t.Errorf("%s: unexpected space or foreign facts", tc.name)
			}
			proof := result.Reason + " " + strings.Join(result.Time.Evidence, " ")
			for _, phrase := range []string{"source-fixed", "byte-copy", "matched from below",
				"empty input still pays", "at least once", "multiplicity"} {
				if !strings.Contains(proof, phrase) {
					t.Errorf("%s: the proof lacks %q:\n%s", tc.name, phrase, proof)
				}
			}
		}
		if len(declaration.Time.Assumptions) == 3 && len(closing.Time.Assumptions) == 3 &&
			&declaration.Time.Assumptions[0] == &closing.Time.Assumptions[0] {
			t.Errorf("%s: declaration and return share the assumption slice", tc.name)
		}
		if len(declaration.Time.Evidence) > 0 && len(closing.Time.Evidence) > 0 &&
			&declaration.Time.Evidence[0] == &closing.Time.Evidence[0] {
			t.Errorf("%s: declaration and return share the evidence slice", tc.name)
		}
		// The rule adds no bound of its own to the tree, so the + expression the
		// return hands back keeps the ordinary rules' outcome. The check is anchored
		// on that expression and not on every expression in the report: a refusal
		// fixture holds unrelated scalar work the ordinary rules do support.
		expression := wantResult(t, report, pairFile, analysis.TargetExpression,
			strings.TrimPrefix(tc.closing, "return "))
		if expression.Time.Supported() {
			t.Errorf("%s: the + expression reports %s, want unknown\n  reason: %s",
				tc.name, describeBound(expression), expression.Reason)
		}
	}
	for _, name := range []string{"Called", "Converted", "Mutable", "Three", "NamedResult"} {
		result := declarationOf(t, report, name)
		if got := describeBound(result); got != boundUnknown {
			t.Errorf("%s: declaration reports %s, want it to stay unknown\n  reason: %s",
				name, got, result.Reason)
		}
	}
}

// stringConcatRefusals holds the well-typed shapes the rule turns away. Where
// the refusal is about the tree, the fixture keeps the signature the rule
// admits, so the refused part is a leaf, the body or a spelling. The package
// level var is the sibling of the constants the positive file uses: a var's
// value can change, so it is runtime storage and not a fixed part.
const stringConcatRefusals = `package demo

type Rank int
type Alias = string

var held = "!"

func Wrap(x string) string { return x }

func NoOp(s string) string { return s + "" }
func NoOpLeft(s string) string { return "" + s }
func Global(s string) string { return held + s }
func Called(s string) string { return Wrap(s) + "!" }
func Converted(s string) string { return string(rune(len("A"))) + s }
func Hidden(s string) string { x := "["; return x + s + "]" }
func (r Rank) Quote(s string) string { return "[" + s + "]" }
func Generic[T any](s string) string { return "[" + s + "]" }
func Blank(_ string) string { return "[]" }
func Unnamed(string, string) string { return "[]" }
func NamedResult(s string) (out string) { return "[" + s + "]" }
func Second(s, t string) string { return "[" + s + "]" }
func TwoParams(s string, t string) string { return "[" + s + "]" }
func Vargs(xs ...string) string { return "[" + xs[0] + "]" }
func AliasedResult(s string) Alias { return "[" + s + "]" }
func AliasedParam(s Alias) string { return "[" + s + "]" }
`

// TestStringConcatRefusalsStayUnknown covers the well-typed refusals: each
// named declaration reports an unknown bound. Every fixture is type-checked
// before the refusal is asserted, so the rule, not a type error, is what
// refuses each shape.
func TestStringConcatRefusalsStayUnknown(t *testing.T) {
	report, _ := analyzeSource(t, stringConcatRefusals)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	for _, name := range []string{
		"NoOp", "NoOpLeft", "Global", "Called", "Converted", "Hidden",
		"Quote", "Generic", "Blank", "Unnamed", "NamedResult", "Second",
		"TwoParams", "Vargs", "AliasedResult", "AliasedParam",
	} {
		result := declarationOf(t, report, name)
		if got := describeBound(result); got != boundUnknown {
			t.Errorf("%s: declaration reports %s, want it to stay unknown\n  reason: %s",
				name, got, result.Reason)
		}
	}
}

// TestStringConcatRefusesDiagnostics covers the ill-typed fixtures. Each holds
// a fixed part that cannot be a plain string: a constant of a defined string
// type, a constant of an integer type, and a constant whose object is invalid.
// Go refuses a defined string type or an integer type next to the predeclared
// string in one + tree, so every fixture is ill typed and both the declaration
// and its sole return stay unknown. The rule's own leaf check would refuse each
// constant too, but the type error is what the reader meets first.
func TestStringConcatRefusesDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name    string
		src     string
		closing string
	}{
		{
			"definedType",
			decl("type Name string", `const named Name = "!"`,
				`func Quote(s string) string { return named + s }`),
			`return named + s`,
		},
		{
			"integerType",
			decl(`const num = 5`,
				`func Quote(s string) string { return num + s }`),
			`return num + s`,
		},
		{
			"invalidConstant",
			decl(`const broken = missingIdent`,
				`func Quote(s string) string { return "[" + s + broken + "]" }`),
			`return "[" + s + broken + "]"`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if !report.IllTyped || len(report.TypeErrors) == 0 {
				t.Fatalf("the fixture should be ill typed, but is not: %v", report.TypeErrors)
			}
			declaration := declarationOf(t, report, "Quote")
			if got := describeBound(declaration); got != boundUnknown {
				t.Errorf("Quote reports %s, want unknown\n  reason: %s", got, declaration.Reason)
			}
			closing := wantResult(t, report, tc.src, analysis.TargetStatement, tc.closing)
			if got := describeBound(closing); got != boundUnknown {
				t.Errorf("the return reports %s, want unknown", got)
			}
		})
	}
}

// TestStringConcatResolvesFixedPartsAcrossFiles pins that a fixed part may
// live in a sibling file: the checker resolves the identifier across the
// package, so a const opening earns the conditional bound in either input
// order, while a var opening stays runtime storage and the declaration stays
// unknown. Both files are well typed in each layout, so the rule, not a type
// error, decides each outcome.
func TestStringConcatResolvesFixedPartsAcrossFiles(t *testing.T) {
	const wrapper = "func Wrap(s string) string { return opening + s }"
	for _, tc := range []struct {
		name, sibling string
		want          string
	}{
		{"const", `const opening = "["`, "Θ(1 + n)/conditional"},
		{"var", `var opening = "["`, "unknown"},
	} {
		sibling := packageInput("sibling.go", tc.sibling)
		call := packageInput("wrapper.go", wrapper)
		for _, layout := range []struct {
			name      string
			selection []source.Snapshot
			wrapper   int
		}{
			{"sibling first", []source.Snapshot{sibling, call}, 1},
			{"wrapper first", []source.Snapshot{call, sibling}, 0},
		} {
			t.Run(tc.name+"/"+layout.name, func(t *testing.T) {
				files, set := syntax.DiscoverTogether(layout.selection)
				reports := packageReports(t, files, set)
				for _, report := range reports {
					if report.IllTyped {
						t.Fatalf("unexpected type errors: %v", report.TypeErrors)
					}
				}
				result := declarationOf(t, reports[layout.wrapper], "Wrap")
				if got := describeBound(result); got != tc.want {
					t.Errorf("Wrap reports %s, want %s\n  reason: %s", got, tc.want, result.Reason)
				}
			})
		}
	}
}
