package analysis_test

import (
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// TestGuardedStringReturns covers the guard rule over a predeclared string
// result: literal and named-constant arms, existing string variables, an
// else arm, chained guards, short declarations and initializers, and the
// assumptions a built-in condition carries. Every fixture names its tested
// function Pick, so the lookup never parses the source.
func TestGuardedStringReturns(t *testing.T) {
	for _, tc := range []struct {
		name, src, want string
		assumptions     int
	}{
		{"literal fallback",
			decl(`func Pick(s string) string { if s == "" { return "none" }; return s }`),
			establishedBound, 0},
		{"literal and else arm",
			decl(`func Pick(s string, ok bool) string { if ok { return s } else { return "missing" } }`),
			establishedBound, 0},
		{"chained guards",
			decl(`func Pick(s string) string { if s == "" { return "none" }; if s == "x" { return "ex" }; return s }`),
			establishedBound, 0},
		{"else if chain",
			decl(`func Pick(s string) string { if s == "" { return "none" } else if s == "x" { return "ex" } else { return s } }`),
			establishedBound, 0},
		{"named constant arm",
			decl(`const Fallback = "none"`, `func Pick(s string) string { if s == "" { return Fallback }; return s }`),
			establishedBound, 0},
		{"two string parameters",
			decl(`func Pick(s, fallback string) string { if s != "" { return s }; return fallback }`),
			establishedBound, 0},
		{"built-in length condition",
			decl(`func Pick(s string) string { if len(s) > 0 { return s }; return "none" }`),
			conditionalBound, 1},
		{"length prefix",
			decl(`func Pick(s string) string { n := len(s); if n == 0 { return "none" }; return s }`),
			conditionalBound, 1},
		{"length initializer",
			decl(`func Pick(s string) string { if n := len(s); n == 0 { return "none" }; return s }`),
			conditionalBound, 1},
		{"both assumptions",
			decl(`func Pick(xs []int, ys []int) string { if len(xs) == 0 { return "none" }; if cap(ys) == 0 { return "empty" }; return "ok" }`),
			conditionalBound, 2},
		{"aliased parameter",
			decl("type Text = string", `func Pick(s Text) string { if s == "" { return "none" }; return s }`),
			establishedBound, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardReturn(t, tc.src, "Pick", tc.want, tc.assumptions)
		})
	}
}

// TestGuardedStringMethods checks the bound and assumptions for each
// receiver shape and for a pointer parameter compared with nil.
func TestGuardedStringMethods(t *testing.T) {
	for _, tc := range []struct {
		name, method, src, want string
		assumptions             int
	}{
		{"pointer receiver field", "Name", decl(
			"type Row struct{ name string }",
			`func (r *Row) Name() string { if r.name == "" { return "unset" }; return r.name }`,
		), establishedBound, 0},
		{"nil guard", "Label", decl(
			"type Row struct{ name string }",
			`func (r *Row) Label() string { if r == nil { return "none" }; return r.name }`,
		), conditionalBound, 1},
		{"scalar receiver", "Tag", decl(
			"type Rank int",
			`func (r Rank) Tag() string { if r == 0 { return "zero" }; return "many" }`,
		), establishedBound, 0},
		{"nil-tested pointer parameter", "Label", decl(
			"type Row struct{ name string }",
			`func Label(p *Row) string { if p == nil { return "none" }; return p.name }`,
		), conditionalBound, 1},
		{"value receiver struct", "Text", decl(
			"type Box struct{ text string }",
			`func (b Box) Text() string { if b.text == "" { return "x" }; return b.text }`,
		), establishedBound, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v", report.TypeErrors)
			}
			checkGuardResult(t, report, tc.method, tc.want, tc.assumptions)
		})
	}
}

// TestGuardedStringReturnsNearMisses covers the arms and signatures the rule
// must turn away: work instead of a descriptor copy, a comparison of two
// variable strings, a converted element of a slice whose element is a defined
// string type, and every shape the scalar guard eligibility already refuses.
// A fixture may carry a helper the ordinary rules prove, which is not what
// this test is about.
func TestGuardedStringReturnsNearMisses(t *testing.T) {
	for _, tc := range []struct{ name, function, src string }{
		{"concatenation arm", "Joined",
			decl(`func Joined(s string) string { if s == "" { return s + "!" }; return s }`)},
		{"call arm", "Called",
			decl("func trim(s string) string { return s }",
				`func Called(s string) string { if s == "" { return trim(s) }; return s }`)},
		{"callback arm", "Cb",
			decl("func apply(f func() string) string { return f() }",
				`func Cb(s string) string { if s == "" { return apply(func() string { return s }) }; return s }`)},
		{"two variable strings", "Both",
			decl(`func Both(a, b string) string { if a == b { return a }; return b }`)},
		{"defined string element arm", "First", decl(
			"type Label string",
			`func First(xs []Label) string { if len(xs) == 0 { return "none" }; return string(xs[0]) }`,
		)},
		{"dereference arm", "Deref",
			decl(`func Deref(p *string) string { if p == nil { return "none" }; return *p }`)},
		{"named result", "Named",
			decl(`func Named(s string) (out string) { if s == "" { return "none" }; return s }`)},
		{"blank parameter", "Blanked",
			decl(`func Blanked(_ string, s string) string { if s == "" { return "none" }; return s }`)},
		{"variadic", "Spread",
			decl(`func Spread(s string, rest ...string) string { if s == "" { return "none" }; return s }`)},
		{"generic", "Gen",
			decl(`func Gen[T ~string](a, b T) string { if a == b { return "x" }; return "y" }`)},
		{"imported parameter type", "Title",
			decl(`import "strings"`,
				`func Title(xs strings.Reader, ok bool) string { if ok { return "a" }; return "b" }`)},
		{"trailing return after else", "Tail",
			decl(`func Tail(s string) string { if s == "" { return "none" } else { return "x" }; return s }`)},
		{"extra statement", "Extra",
			decl(`func Extra(s string) string { if s == "" { return "none" }; println(s); return s }`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardRefusal(t, tc.src, tc.function)
		})
	}
}

// TestGuardedLiteralStringJoins covers the one concatenation a guarded string
// result may hold: a + tree whose every leaf is a string literal, which the
// compiler folds into a single constant before the call runs. Parentheses and
// nesting stay transparent, the join may sit on the early arm, the fallback or
// an else block, and the proof is the same fixed-size descriptor copy every
// other string arm carries. A built-in condition still brings its own
// assumption, and a defined string result follows the same rule.
func TestGuardedLiteralStringJoins(t *testing.T) {
	for _, tc := range []struct {
		name, function, src, want string
		assumptions               int
	}{
		{"constant concatenation arm", "ConstJoin",
			decl(`func ConstJoin(s string) string { if s == "" { return "a" + "b" }; return s }`),
			establishedBound, 0},
		{"fallback arm", "Joined",
			decl(`func Joined(s string) string { if s == "" { return s }; return "a" + "b" }`),
			establishedBound, 0},
		{"else arm", "Joined",
			decl(`func Joined(s string) string { if s == "" { return "a" + "b" } else { return s } }`),
			establishedBound, 0},
		{"three literals on one arm", "Joined",
			decl(`func Joined(s string) string { if s == "" { return "a" + "b" + "c" }; return s }`),
			establishedBound, 0},
		{"parenthesized operands", "Joined",
			decl(`func Joined(s string) string { if s == "" { return ("a") + ("b") }; return s }`),
			establishedBound, 0},
		{"nested joins", "Joined",
			decl(`func Joined(s string) string { if s == "" { return ("a" + ("b" + "c")) + "d" }; return s }`),
			establishedBound, 0},
		{"empty literals", "Joined",
			decl(`func Joined(s string) string { if s == "" { return "" + "" }; return s }`),
			establishedBound, 0},
		{"chained guards", "Joined",
			decl(`func Joined(s string) string { if s == "" { return "a" + "b" }; if s == "x" { return "c" + "d" }; return s }`),
			establishedBound, 0},
		{"pointer method", "Label", decl(
			"type Row struct{ name string }",
			`func (r *Row) Label() string { if r.name == "" { return "un" + "set" }; return r.name }`,
		), establishedBound, 0},
		{"beside a scalar result", "Joined",
			decl(`func Joined(s string) (string, bool) { if s == "" { return "a" + "b", false }; return s, true }`),
			establishedBound, 0},
		{"defined string result", "Basic", decl(
			"type Level string",
			`func Basic(l Level) Level { if l == "" { return "ba" + "sic" }; return l }`,
		), establishedBound, 0},
		{"built-in condition", "Joined",
			decl(`func Joined(s string) string { if len(s) == 0 { return "a" + "b" }; return s }`),
			conditionalBound, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardReturn(t, tc.src, tc.function, tc.want, tc.assumptions)
		})
	}
}

// TestGuardedLiteralStringJoinsRefusals covers the operands the fold must not
// reach: anything the compiler cannot settle from the literals alone, and any
// path whose cost the rules do not know. A call that looks constant in
// isolation could resolve to an ordinary function in another file, so a call
// leaf is refused exactly like a variable one.
func TestGuardedLiteralStringJoinsRefusals(t *testing.T) {
	for _, tc := range []struct{ name, function, src string }{
		{"an unrelated variable operand", "Joined",
			decl(`func Joined(s, t string) string { if s == "" { return "a" + t }; return s }`)},
		{"a named constant operand", "Joined",
			decl(`const suffix = "!"`,
				`func Joined(s string) string { if s == "" { return "a" + suffix }; return s }`)},
		{"a call operand", "Joined",
			decl("func trim(s string) string { return s }",
				`func Joined(s string) string { if s == "" { return "a" + trim(s) }; return s }`)},
		{"a built-in call operand", "Joined",
			decl(`func Joined(s string) string { if s == "" { return "a" + min("b", "c") }; return s }`)},
		{"a conversion operand", "Joined",
			decl(`func Joined(s string) string { if s == "" { return string("a") + "b" }; return s }`)},
		{"a dereference operand", "Joined",
			decl(`func Joined(p *string) string { if p == nil { return "a" + *p }; return "x" }`)},
		{"an unresolved call on another path", "Joined",
			decl("func trim(s string) string { return s }",
				`func Joined(s string) string { if s == "" { return "a" + "b" }; return trim(s) }`)},
		{"an uncosted result beside the join", "Joined",
			decl("var work func() int",
				`func Joined(s string) (string, int) { if s == "" { return "a" + "b", work() }; return "", 0 }`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardRefusal(t, tc.src, tc.function)
		})
	}
}

// TestGuardedLiteralStringJoinsRejectsBrokenTypeNames holds the line the fold
// must not cross: the proof rests on the types the checker recovers, and a
// redeclared name still leaves one usable, so a proved join beside a type name
// the checker rejected keeps the declaration unknown. The rejected name reaches
// a result, a declaration derived from it, a receiver and a parameter alike,
// and a sibling file of the same package carries it too, while a declaration
// that reads no faulty name keeps its bound.
func TestGuardedLiteralStringJoinsRejectsBrokenTypeNames(t *testing.T) {
	t.Run("a result and a derived result", func(t *testing.T) {
		src := decl(
			"type Broken string",
			"type Broken int",
			"type Derived Broken",
			`func Bad(b bool) Broken { if b { return "a" + "b" }; return "y" }`,
			`func Indirect(b bool) Derived { if b { return "a" + "b" }; return "y" }`,
			`func Good(b bool) string { if b { return "a" + "b" }; return "y" }`,
		)
		report, _ := analyzeSource(t, src)
		if !report.IllTyped || len(report.TypeErrors) == 0 {
			t.Fatalf("the fixture should be ill typed, but is not: %v", report.TypeErrors)
		}
		wantUnknownDecl(t, report, "Bad")
		wantUnknownDecl(t, report, "Indirect")
		kept := declarationOf(t, report, "Good")
		if got := describeBound(kept); got != establishedBound {
			t.Errorf("Good reports %s beside a faulty declaration, want %s\n  reason: %s",
				got, establishedBound, kept.Reason)
		}
	})
	t.Run("a receiver and a parameter", func(t *testing.T) {
		src := decl(
			"type R struct{ mode bool }",
			"type R int",
			`func (r *R) Bad() string { if r.mode { return "a" + "b" }; return "y" }`,
			"type Row struct{ mode bool }",
			`func (r *Row) Fine() string { if r.mode { return "a" + "b" }; return "y" }`,
			"type Flag bool",
			"type Flag int",
			`func Flagged(f Flag) string { if f { return "a" + "b" }; return "y" }`,
			`func Sound(f bool) string { if f { return "a" + "b" }; return "y" }`,
		)
		report, _ := analyzeSource(t, src)
		if !report.IllTyped || len(report.TypeErrors) == 0 {
			t.Fatalf("the fixture should be ill typed, but is not: %v", report.TypeErrors)
		}
		wantUnknownDecl(t, report, "Bad")
		wantUnknownDecl(t, report, "Flagged")
		for _, name := range []string{"Fine", "Sound"} {
			kept := declarationOf(t, report, name)
			if got := describeBound(kept); got != establishedBound {
				t.Errorf("%s reports %s beside a faulty declaration, want %s\n  reason: %s",
					name, got, establishedBound, kept.Reason)
			}
		}
	})
	t.Run("a sibling file of the same package", func(t *testing.T) {
		broken := "type Broken string\n\ntype Broken int"
		use := `func Bad(b bool) Broken { if b { return "a" + "b" }; return "y" }`
		sound := `func Fine(b bool) string { if b { return "a" + "b" }; return "y" }`
		for _, paths := range [][2]string{{"a.go", "z.go"}, {"z.go", "a.go"}} {
			files, set := syntax.DiscoverTogether([]source.Snapshot{
				packageInput(paths[0], broken),
				packageInput(paths[1], use),
				packageInput("m.go", sound),
			})
			reports := packageReports(t, files, set)
			wantUnknownDecl(t, reports[1], "Bad")
			kept := declarationOf(t, reports[2], "Fine")
			if got := describeBound(kept); got != establishedBound {
				t.Errorf("%s-%s: Fine reports %s beside a faulty sibling, want %s\n  reason: %s",
					paths[0], paths[1], got, establishedBound, kept.Reason)
			}
		}
	})
}

// TestGuardedLiteralStringJoinsEvidence checks what the proof says: the fold is
// a compile-time value, the return still copies one fixed-size descriptor, and
// neither the literal text nor a claim about the joined contents appears.
func TestGuardedLiteralStringJoinsEvidence(t *testing.T) {
	checkGuardProof(t,
		decl(`func Joined(s string) string { if s == "" { return "zebra" + "!" }; return s }`),
		"Joined",
		[]string{"compile-time", "fixed-size string descriptor", "Θ(1)"},
		[]string{"zebra", "scalar"})
}

// TestGuardedLiteralStringJoinsKeepScope holds the line the declaration proof
// must not move: the guard and the join keep the standalone results the ordinary
// rules give them, so only the declaration gains the bound. The variable return is
// no longer standalone-unknown: the variable return rule gives it a bound of its
// own, which is not the guard's and not the join's.
func TestGuardedLiteralStringJoinsKeepScope(t *testing.T) {
	src := decl(`func Joined(s string) string { if s == "" { return "zebra" + "!" }; return s }`)
	checkGuardScope(t, src, "Joined", establishedBound, "if s ==", `return "zebra" + "!"`)
	report, _ := analyzeSource(t, src)
	wantVariableReturn(t, report, src, "return s")
}

// TestGuardedLiteralStringJoinsStayOutOfDirectReturns holds the shared-rule
// boundary: the direct result rule runs the same result checks through
// guardReturnResults, and a join there keeps its declaration unknown exactly as
// it was before the guard rule gained the fold.
func TestGuardedLiteralStringJoinsStayOutOfDirectReturns(t *testing.T) {
	for _, tc := range []struct{ name, function, src string }{
		{"a pair beside a Boolean", "Pair",
			decl(`func Pair() (string, bool) { return "zebra" + "!", false }`)},
		{"two strings", "Pair",
			decl(`func Pair() (string, string) { return "zebra" + "!", "!" }`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardRefusal(t, tc.src, tc.function)
		})
	}
}

// TestGuardedStringReturnsIllTyped covers inputs the checker refuses inside
// the declaration: every function result must report unknown.
func TestGuardedStringReturnsIllTyped(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"condition compares a string to an int",
			decl(`func Bad(s string) string { if s == 0 { return "none" }; return s }`)},
		{"arm returns an int",
			decl(`func Bad2(s string) string { if s == "" { return 0 }; return s }`)},
		{"arm joins a literal to an int",
			decl(`func Bad3(s string) string { if s == "" { return "a" + 1 }; return s }`)},
		{"field is not a string",
			decl("type Row struct{ count int }",
				`func (r *Row) Name() string { if r.count == 0 { return "x" }; return r.name }`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if !report.IllTyped || len(report.TypeErrors) == 0 {
				t.Fatalf("the fixture should be ill typed, but is not: %v", report.TypeErrors)
			}
			for _, result := range report.Results {
				if result.Kind != analysis.TargetFunction {
					continue
				}
				if got := describeBound(result); got != boundUnknown {
					t.Errorf("%s reports %s, want %s", result.Name, got, boundUnknown)
				}
			}
		})
	}
}

// TestGuardedStringEvidence checks what the proof says. A string guard names
// the fixed-size descriptor, never a scalar return, and the sequence and short
// declaration wording stays accurate for the shape it covers.
func TestGuardedStringEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		function  string
		forbidden []string
		required  []string
	}{
		{
			"one guard",
			decl(`func OrDefault(s string) string { if s == "" { return "none" }; return s }`),
			"OrDefault",
			[]string{"scalar"},
			[]string{"fixed-size string descriptor", "one boolean condition", "Θ(1)"},
		},
		{
			"chained guards",
			decl(`func Chain(s string) string { if s == "" { return "none" }; if s == "x" { return "ex" }; return s }`),
			"Chain",
			[]string{"scalar", "one boolean condition", "two paths"},
			[]string{"fixed-size string descriptor", "maximum number of conditions"},
		},
		{
			"short declaration",
			decl(`func Counted(s string) string { n := len(s); if n == 0 { return "none" }; return s }`),
			"Counted",
			[]string{"scalar", "without an initializer"},
			[]string{"fixed-size string descriptor", "short declaration"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardProof(t, tc.src, tc.function, tc.required, tc.forbidden)
		})
	}
}

// TestGuardedStringStatementScope covers the facts the declaration proof must
// not disturb: the if statement stays unknown in isolation, and both returns
// carry the local bound of their own rule instead of the guard's — the literal
// return the literal-return rule's, and the variable return the variable return
// rule's.
func TestGuardedStringStatementScope(t *testing.T) {
	src := decl(`func OrDefault(s string) string { if s == "" { return "none" }; return s }`)
	report, _ := analyzeSource(t, src)
	checkGuardScope(t, src, "OrDefault", establishedBound, "if s ==")
	wantVariableReturn(t, report, src, "return s")
	stmt := wantResult(t, report, src, analysis.TargetStatement, `return "none"`)
	if got := describeBound(stmt); got != establishedBound {
		t.Errorf("the guarded return %q reports %s, want %s\n  reason: %s",
			`return "none"`, got, establishedBound, stmt.Reason)
	}
	if len(stmt.Time.Assumptions) != 0 || stmt.Space != nil || carriesAForeignFact(stmt) {
		t.Errorf("carried assumptions, storage or foreign facts: %+v", stmt)
	}
}

// TestStringGuardLeavesLeafCallsUnknown holds the line the scalar rules draw:
// a string guard does not make its declaration a scalar leaf, so a call of it
// still carries no constant cost.
func TestStringGuardLeavesLeafCallsUnknown(t *testing.T) {
	src := decl(
		`func OrDefault(s string) string { if s == "" { return "none" }; return s }`,
		`func Use() string { return OrDefault("x") }`,
	)
	report, _ := analyzeSource(t, src)
	if got := describeBound(declarationOf(t, report, "Use")); got != boundUnknown {
		t.Errorf("Use reports %s, want %s: a string guard is not a scalar leaf", got, boundUnknown)
	}
}

// TestGuardedStringSliceReads covers the one subscript a guarded string result
// may take: one element of a slice of the built-in string, alone or beside
// scalars, in any position. The proof is the cost of the read — the index, one
// bounds check and the descriptor copy — and never a claim that the index is in
// range. An assumption a subscript carries reaches the declaration even when no
// guard mentions a built-in, and the same one from several reads is listed once.
func TestGuardedStringSliceReads(t *testing.T) {
	for _, tc := range []struct {
		name, function, src, want string
		assumptions               int
	}{
		{"first element", "First", decl(
			`func First(xs []string) string { if len(xs) == 0 { return "none" }; return xs[0] }`,
		), conditionalBound, 1},
		{"last element", "Last", decl(
			`func Last(xs []string) string { if len(xs) == 0 { return "none" }; return xs[len(xs)-1] }`,
		), conditionalBound, 1},
		{"a pair over the first element", "First", decl(
			`func First(xs []string) (string, bool) { if len(xs) == 0 { return "", false }; return xs[0], true }`,
		), conditionalBound, 1},
		{"a pair over the last element", "Last", decl(
			`func Last(xs []string) (string, bool) { if len(xs) == 0 { return "", false }; return xs[len(xs)-1], true }`,
		), conditionalBound, 1},
		{"a read between two scalars", "Pick", decl(
			`func Pick(xs []string, n int) (int, string, bool) { if len(xs) == 0 { return 0, "", false }; return n, xs[0], true }`,
		), conditionalBound, 1},
		{"variable index", "At", decl(
			`func At(xs []string, i int) string { if len(xs) == 0 { return "none" }; return xs[i] }`,
		), conditionalBound, 1},
		{"variable index without a built-in", "At", decl(
			`func At(xs []string, i int) string { if i < 0 { return "none" }; return xs[i] }`,
		), establishedBound, 0},
		{"parenthesized subscript", "First", decl(
			`func First(xs []string) string { if len(xs) == 0 { return "none" }; return (xs[0]) }`,
		), conditionalBound, 1},
		{"named slice", "First", decl(
			"type Names []string",
			`func First(xs Names) string { if len(xs) == 0 { return "none" }; return xs[0] }`,
		), conditionalBound, 1},
		{"aliased element", "First", decl(
			"type Text = string",
			`func First(xs []Text) string { if len(xs) == 0 { return "none" }; return xs[0] }`,
		), conditionalBound, 1},
		{"field behind an eligible receiver", "Head", decl(
			"type Box struct{ Names []string }",
			`func (b *Box) Head() string { if len(b.Names) == 0 { return "none" }; return b.Names[0] }`,
		), conditionalBound, 1},
		{"length only in the index", "Tail", decl(
			`func Tail(xs []string, ok bool) string { if !ok { return "none" }; return xs[len(xs)-1] }`,
		), conditionalBound, 1},
		{"capacity only in the index", "Tail", decl(
			`func Tail(xs []string, ok bool) string { if !ok { return "none" }; return xs[cap(xs)-1] }`,
		), conditionalBound, 1},
		{"two reads merging one assumption", "Ends", decl(
			`func Ends(xs, ys []string) (string, string) { if len(xs) == 0 { return "", "" }; return xs[len(xs)-1], ys[len(ys)-1] }`,
		), conditionalBound, 1},
		{"two reads merging two assumptions", "Ends", decl(
			`func Ends(xs, ys []string) (string, string) { if len(xs) == 0 { return "", "" }; return xs[len(xs)-1], ys[cap(ys)-1] }`,
		), conditionalBound, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardReturn(t, tc.src, tc.function, tc.want, tc.assumptions)
		})
	}
}

// TestGuardedStringSliceReadsRefusals covers the reads the rule turns away.
// Each keeps the guard and the signature the rule admits, so the refused part
// is the read itself: a base that is not a plain slice reference, an element
// that is not the built-in string, an index the rules cannot cost, or an
// expression that is not a read of anything.
func TestGuardedStringSliceReadsRefusals(t *testing.T) {
	for _, tc := range []struct{ name, function, src string }{
		{"a map field", "Head", decl(
			"type Box struct{ Words map[int]string }",
			`func (b *Box) Head() string { if len(b.Words) == 0 { return "none" }; return b.Words[0] }`,
		)},
		{"an array element", "Head", decl(
			"type Box struct{ Names [2]string }",
			`func (b *Box) Head(ok bool) string { if !ok { return "none" }; return b.Names[1] }`,
		)},
		{"a call base", "First", decl(
			"func rest(xs []string) []string { return xs }",
			`func First(xs []string) string { if len(xs) == 0 { return "none" }; return rest(xs)[0] }`,
		)},
		{"a slice view", "First", decl(
			`func First(xs []string) string { if len(xs) == 0 { return "none" }; return xs[1:][0] }`,
		)},
		{"a nested subscript", "First", decl(
			`func First(rows [][]string) string { if len(rows) == 0 { return "none" }; return rows[0][1] }`,
		)},
		{"a conversion of an element", "First", decl(
			`func First(rs []rune) string { if len(rs) == 0 { return "none" }; return string(rs[0]) }`,
		)},
		{"an uncosted index", "First", decl(
			"var work func() int",
			`func First(xs []string) string { if len(xs) == 0 { return "none" }; return xs[work()] }`,
		)},
		{"an uncosted scalar in a middle branch", "Mid", decl(
			"var work func() int",
			`func Mid(xs []string) (string, int, bool) { if len(xs) == 0 { return "", 0, false } else if len(xs) > 2 { return xs[0], work(), true } else { return "", 0, false } }`,
		)},
		{"an uncosted index in a middle branch", "Mid", decl(
			"var work func() int",
			`func Mid(xs []string) (int, string, bool) { if len(xs) == 0 { return 0, "", false } else if len(xs) > 2 { return 1, xs[work()], true } else { return 0, "", false } }`,
		)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardRefusal(t, tc.src, tc.function)
		})
	}
}

// TestGuardedStringSliceReadsIllTyped covers the malformed reads.
func TestGuardedStringSliceReadsIllTyped(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"a string index into a slice",
			decl(`func Bad(xs []string) string { if len(xs) == 0 { return "none" }; return xs["x"] }`)},
		{"an element of another type",
			decl(`func Bad(xs []int) (string, bool) { if len(xs) == 0 { return "", false }; return xs[0], true }`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardIllTyped(t, tc.src, "Bad")
		})
	}
}

// TestGuardedStringSliceReadsEvidence checks what the proof of a string result
// says. An indexed result names the index, the bounds check and the descriptor
// copy and never claims the index is in range; a declaration with no indexed
// result keeps the explanation it already had.
func TestGuardedStringSliceReadsEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, src, function string
		required, forbidden []string
	}{
		{
			"an indexed result",
			decl(`func First(xs []string) (string, bool) { if len(xs) == 0 { return "", false }; return xs[0], true }`),
			"First",
			[]string{"index", "bounds check", "fixed-size descriptor"},
			[]string{"in bounds", "in range"},
		},
		{
			"no indexed result",
			decl(`func Present(s string) (string, bool) { if s == "" { return "", false }; return s, true }`),
			"Present",
			[]string{"fixed-size descriptor"},
			[]string{"subscript", "bounds check"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardProof(t, tc.src, tc.function, tc.required, tc.forbidden)
		})
	}
}

// TestGuardedStringSliceReadsKeepScope holds the line the declaration proof must
// not move: the guard and the returns keep the standalone results the ordinary
// rules give them, and only the declaration covers the element read.
func TestGuardedStringSliceReadsKeepScope(t *testing.T) {
	src := decl(`func First(xs []string) (string, bool) { if len(xs) == 0 { return "", false }; return xs[0], true }`)
	checkGuardScope(t, src, "First", conditionalBound, "if len(xs)", `return "", false`, "return xs[0], true")
}
