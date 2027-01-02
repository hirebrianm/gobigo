package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// appendCloneBuiltIn is the assumption every append-clone bound carries: the
// call the shape spells is the language's own append.
const appendCloneBuiltIn = "append resolves to the built-in"

// TestAppendCloneIsConditionalLinear checks the supported shape in all three
// scopes the rule records: the declaration, its sole return and the append call
// each report an independent conditional Θ(1 + symbol) bound over the parameter's
// byte length, with the dimension the QA byte-length check admits. Both
// destination forms and both input spellings are covered, including the
// parameter named n that reserves the first symbol of the closed byte-length
// set. Every fixture is type-checked before its bound is asserted, no target
// claims a foreign fact — the declaration's own storage record is proved apart
// from this bound and is asserted in its own test, and no statement or
// expression inside it carries one — the report claims no modeled operation,
// and no reason, evidence slice or assumption slice is shared between the
// three targets. The nil form's destination conversion is its own
// expression target and keeps its unknown cost, while the literal form has no
// extra expression target at all.
func TestAppendCloneIsConditionalLinear(t *testing.T) {
	for _, tc := range []struct {
		name        string
		function    string
		parameter   string
		symbol      string
		stringInput bool
		source      string
		call        string
		inner       string
	}{
		{
			name: "nil conversion", function: "Snapshot", parameter: "data", symbol: "n",
			source: "func Snapshot(data []byte) []byte { return append([]byte(nil), data...) }",
			call:   "append([]byte(nil), data...)", inner: "[]byte(nil)",
		},
		{
			name: "empty literal", function: "Seed", parameter: "data", symbol: "n",
			source: "func Seed(data []byte) []byte { return append([]byte{}, data...) }",
			call:   "append([]byte{}, data...)",
		},
		{
			name: "parameter owns n", function: "OwnsN", parameter: "n", symbol: "m",
			source: "func OwnsN(n []byte) []byte { return append([]byte(nil), n...) }",
			call:   "append([]byte(nil), n...)", inner: "[]byte(nil)",
		},
		{
			name: "string nil conversion", function: "Snapshot", parameter: "s", symbol: "n", stringInput: true,
			source: "func Snapshot(s string) []byte { return append([]byte(nil), s...) }",
			call:   "append([]byte(nil), s...)", inner: "[]byte(nil)",
		},
		{
			name: "string empty literal", function: "Seed", parameter: "s", symbol: "n", stringInput: true,
			source: "func Seed(s string) []byte { return append([]byte{}, s...) }",
			call:   "append([]byte{}, s...)",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(tc.source)
			checkFixtureClean(t, src)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v", report.TypeErrors)
			}
			if report.ModeledOperation {
				t.Error("the report claims a modeled operation")
			}
			want := "Θ(1 + " + tc.symbol + ")/conditional"
			dim := analysis.Dimension{Name: tc.parameter, Symbol: tc.symbol,
				Definition: tc.symbol + " = len(" + tc.parameter + ") in bytes"}
			reasons := map[string]bool{}
			evidence := map[*string]bool{}
			assumptions := map[*string]bool{}
			for _, anchor := range []string{"func " + tc.function, "return append", tc.call} {
				result := resultAt(t, report, src, anchor)
				b := result.Time
				// The declaration carries the storage record this family proves beside
				// its time bound. It is a second proof of the same declaration and not a
				// foreign fact of this bound, so it is set aside here and asserted in
				// TestAppendCloneSpaceIsConditional.
				timeOnly := result
				if anchor == "func "+tc.function {
					timeOnly.Space = nil
				}
				if describeBound(result) != want || b.Growth != analysis.GrowthLinear ||
					b.Dimension != dim || carriesAForeignFact(timeOnly) || result.Reason == "" {
					t.Fatalf("unexpected bound for %q:\n%s", anchor, dumpResults(report))
				}
				phrases := []string{"zero length and zero capacity", "byte-copy model",
					"still pays the constant setup", dim.Definition}
				if tc.stringInput {
					phrases = append(phrases, "no rune decoding", "invalid UTF-8")
				}
				text := strings.Join(b.Evidence, " ")
				for _, phrase := range phrases {
					if !strings.Contains(text, phrase) {
						t.Fatalf("missing evidence %q for %q:\n%s", phrase, anchor, dumpResults(report))
					}
				}
				if tc.stringInput && strings.Contains(text, "nil parameter") {
					t.Errorf("the string form claims a nil parameter at %q:\n%s", anchor, dumpResults(report))
				}
				joined := strings.Join(b.Assumptions, " | ")
				for _, phrase := range []string{appendCloneBuiltIn, "predeclared type byte",
					"completes successfully", "byte-copy cost model"} {
					if !strings.Contains(joined, phrase) {
						t.Fatalf("assumptions do not state %q for %q:\n%s", phrase, anchor, dumpResults(report))
					}
				}
				// The nil shadow qualifies the []byte(nil) destination alone and the
				// string shadow the string input alone, so the count is exact both ways.
				count := 3
				if tc.inner != "" {
					count++
				}
				if tc.stringInput {
					count++
				}
				if len(b.Assumptions) != count {
					t.Fatalf("assumption count = %d, want %d at %q:\n%s",
						len(b.Assumptions), count, anchor, dumpResults(report))
				}
				if tc.inner != "" && !strings.Contains(joined, "predeclared nil") {
					t.Fatalf("the nil form must carry the nil shadow at %q:\n%s",
						anchor, dumpResults(report))
				}
				if tc.inner == "" && strings.Contains(joined, "predeclared nil") {
					t.Fatalf("the literal form must not carry the nil shadow at %q:\n%s",
						anchor, dumpResults(report))
				}
				stringShadow := strings.Contains(joined, "predeclared type string")
				if stringShadow != tc.stringInput {
					t.Fatalf("string shadow = %v, want %v at %q:\n%s",
						stringShadow, tc.stringInput, anchor, dumpResults(report))
				}
				if reasons[result.Reason] || evidence[&b.Evidence[0]] || assumptions[&b.Assumptions[0]] {
					t.Errorf("scope or mutable proof data shared at %q", anchor)
				}
				reasons[result.Reason] = true
				evidence[&b.Evidence[0]] = true
				assumptions[&b.Assumptions[0]] = true
			}
			if tc.inner != "" {
				inner := resultAt(t, report, src, tc.inner)
				if inner.Kind != analysis.TargetExpression {
					t.Errorf("the destination conversion kind = %v, want expression", inner.Kind)
				}
				if got := describeBound(inner); got != boundUnknown {
					t.Errorf("the destination conversion reports %s, want it to stay unknown:\n%s",
						got, dumpResults(report))
				}
			}
		})
	}
}

// checkAppendCloneRefusal asserts the well-typed refusal: the fixture type-checks
// cleanly, the named declaration reports an unknown cost, and no result anywhere
// carries the append proof or the storage record of the same family. The clean
// fixture is what pins each refusal to the rule's own check and not to a type
// error, and the report-wide scan shows neither claim appears for a shape the
// rule refuses.
func checkAppendCloneRefusal(t *testing.T, src, function string) {
	t.Helper()
	checkFixtureClean(t, src)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture should be well typed, but is not: %v", report.TypeErrors)
	}
	result := declarationOf(t, report, function)
	if got := describeBound(result); got != boundUnknown {
		t.Errorf("%s reports %s, want %s\n  reason: %s", function, got, boundUnknown, result.Reason)
	}
	for _, r := range report.Results {
		if strings.Contains(strings.Join(r.Time.Assumptions, " | "), appendCloneBuiltIn) {
			t.Errorf("the %s result %q carries the append proof:\n%s", r.Kind, r.Name, dumpResults(report))
		}
		if r.Space != nil {
			t.Errorf("the %s result %q states a storage record the shape did not earn:\n%s",
				r.Kind, r.Name, dumpResults(report))
		}
	}
}

// TestAppendCloneRefusals covers the well-typed boundaries the rule refuses:
// each fixture keeps the supported shape except for the one edit named, the
// checker reports no problem, and the declaration keeps its unknown cost.
func TestAppendCloneRefusals(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"prefilled literal", decl("func F(data []byte) []byte { return append([]byte{0xff}, data...) }")},
		{"different source", decl("var fallback []byte",
			"func F(data []byte) []byte { return append([]byte(nil), fallback...) }")},
		{"conversion of data", decl("func F(data []byte) []byte { return append([]byte(nil), []byte(data)...) }")},
		{"existing destination", decl("func F(data []byte) []byte { return append(data, data...) }")},
		{"defined parameter", decl("type Bytes []byte",
			"func F(data Bytes) []byte { return append([]byte(nil), data...) }")},
		{"aliased parameter", decl("type Alias = []byte",
			"func F(data Alias) []byte { return append([]byte(nil), data...) }")},
		{"defined result", decl("type Bytes []byte",
			"func F(data []byte) Bytes { return append([]byte(nil), data...) }")},
		{"rune slice", decl("func F(data []rune) []rune { return append([]rune(nil), data...) }")},
		{"uint8 result", decl("func F(data []byte) []uint8 { return append([]byte(nil), data...) }")},
		{"extra work", decl("func F(data []byte) []byte { _ = data; return append([]byte(nil), data...) }")},
		{"two parameters", decl("func F(data, more []byte) []byte { return append([]byte(nil), data...) }")},
		{"named result", decl("func F(data []byte) (out []byte) { return append([]byte(nil), data...) }")},
		{"method receiver", decl("func (d Data) F(data []byte) []byte { return append([]byte(nil), data...) }",
			"type Data struct{}")},
		// The string input is admitted only in the plain predeclared spelling, so a
		// defined or aliased string and a spelling the checker resolves to another
		// type are refused by the parameter's own spelling and resolution, and a
		// conversion of it by the operand's resolution.
		{"defined string parameter", decl("type Label string",
			"func F(s Label) []byte { return append([]byte(nil), s...) }")},
		{"aliased string parameter", decl("type Alias = string",
			"func F(s Alias) []byte { return append([]byte(nil), s...) }")},
		{"shadowed string", decl("type string = []byte",
			"func F(s string) []byte { return append([]byte(nil), s...) }")},
		{"converted string operand", decl("func F(s string) []byte { return append([]byte(nil), string(s)...) }")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkAppendCloneRefusal(t, tc.src, "F")
		})
	}
}

// TestAppendCloneBlankFunction refuses the blank declaration name even though
// the body holds the supported shape.
func TestAppendCloneBlankFunction(t *testing.T) {
	checkAppendCloneRefusal(t, decl("func _(data []byte) []byte { return append([]byte(nil), data...) }"), "_")
}

// TestAppendCloneRealShadowAppend keeps the builtin claim on the checker's
// object and never on the spelling: a valid variadic function declared as
// append in the same file shadows the built-in, the call stays well typed, and
// the rule refuses it instead of trusting the name.
func TestAppendCloneRealShadowAppend(t *testing.T) {
	const src = `package demo

func append(dst []byte, src ...byte) []byte { return dst }

func F(data []byte) []byte { return append([]byte(nil), data...) }
`
	checkAppendCloneRefusal(t, src, "F")
}

// TestAppendCloneShadowedNil keeps the nil claim on the predeclared object: a
// package-level var named nil shadows the predeclared nil, the conversion
// []byte(nil) stays well typed, and the nil form is refused.
func TestAppendCloneShadowedNil(t *testing.T) {
	const src = `package demo

var nil []byte

func F(data []byte) []byte { return append([]byte(nil), data...) }
`
	checkAppendCloneRefusal(t, src, "F")
}

// TestAppendCloneGuardRefusals covers the guarded spelling's own boundary. Each
// fixture is the supported two-statement shape except for the one edit named, the
// checker reports no problem, and neither the time bound nor the storage record of
// the same family is proved for it.
//
// The guard is what lets the copy be skipped, so the rule reads it for exactly two
// things: that the tested operand is the parameter itself, by the checker's own
// object, and that the branch leaves with the predeclared nil. Anything else leaves
// the copy's precondition unproved, including the reversed comparison, which is the
// one edit that would make the guard skip the copy for every non-nil argument.
func TestAppendCloneGuardRefusals(t *testing.T) {
	const copy = "return append([]byte{}, data...)"
	for _, tc := range []struct{ name, src string }{
		{
			"guard tests another variable",
			decl("var other []byte", "func F(data []byte) []byte { if other == nil { return nil }; "+copy+" }"),
		},
		{
			"guard returns the parameter",
			decl("func F(data []byte) []byte { if data == nil { return data }; " + copy + " }"),
		},
		{
			"guard returns a fresh literal",
			decl("func F(data []byte) []byte { if data == nil { return []byte{} }; " + copy + " }"),
		},
		{
			"guard compares with an inequality",
			decl("func F(data []byte) []byte { if data != nil { return nil }; " + copy + " }"),
		},
		{
			"guard body assigns instead of returning",
			decl("func F(data []byte) []byte { if data == nil { _ = data }; " + copy + " }"),
		},
		{
			"guard body holds two statements",
			decl("func F(data []byte) []byte { if data == nil { _ = data; return nil }; " + copy + " }"),
		},
		{
			"guard carries an init",
			decl("func F(data []byte) []byte { if x := data; x == nil { return nil }; " + copy + " }"),
		},
		{
			"guard carries an else",
			decl("func F(data []byte) []byte { if data == nil { return nil } else { _ = data }; " + copy + " }"),
		},
		{
			"extra work ahead of the guard",
			decl("func F(data []byte) []byte { _ = data; if data == nil { return nil }; " + copy + " }"),
		},
		{
			"prefilled destination under a guard",
			decl("func F(data []byte) []byte { if data == nil { return nil }; return append([]byte{0xff}, data...) }"),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkAppendCloneRefusal(t, tc.src, "F")
		})
	}
}

// TestAppendCloneGuardedNilShadow keeps the guard's nil on the predeclared object.
// A package-level var named nil shadows it, and Go itself refuses the comparison a
// slice can only make against the untyped nil, so the checker reports the problem
// and neither proof reaches the shape.
func TestAppendCloneGuardedNilShadow(t *testing.T) {
	const src = `package demo

var nil []byte

func F(data []byte) []byte {
	if data == nil {
		return nil
	}
	return append([]byte{}, data...)
}
`
	checkGuardIllTyped(t, src, "F")
	report, _ := analyzeSource(t, src)
	for _, result := range report.Results {
		if result.Space != nil {
			t.Errorf("the %s result %q states a storage record for an ill-typed guard:\n%s",
				result.Kind, result.Name, dumpResults(report))
		}
	}
}

// TestAppendCloneGuardedIsSupported keeps the two-statement spelling on the same
// conditions as the direct one: the declaration reports the same conditional
// Θ(1 + n) bound over its own parameter's byte length, and the storage rule of the
// same shape still proves what one invocation sets aside.
//
// The guard decides which of two paths one invocation takes, so one invocation
// takes the bound in total and each of the three targets names the branch it sits
// on: the declaration states the constant-time nil exit beside the copy, and the
// return and the append call state the copy only for the executions that reach it.
// Nothing is claimed for the guard's own statements, which run no append.
func TestAppendCloneGuardedIsSupported(t *testing.T) {
	const src = `package demo

func Clone(data []byte) []byte {
	if data == nil {
		return nil
	}
	return append([]byte{}, data...)
}
`
	checkFixtureClean(t, src)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	if report.ModeledOperation {
		t.Error("the report claims a modeled operation")
	}
	declaration := declarationOf(t, report, "Clone")
	if got := describeBound(declaration); got != "Θ(1 + n)/conditional" {
		t.Fatalf("Clone reports %s, want the conditional linear bound\n  reason: %s", got, declaration.Reason)
	}
	bound := declaration.Time
	if bound.Growth != analysis.GrowthLinear {
		t.Errorf("Clone growth = %v, want the linear class", bound.Growth)
	}
	if dimension := bound.Dimension; dimension != (analysis.Dimension{
		Name: "data", Symbol: "n", Definition: "n = len(data) in bytes",
	}) {
		t.Errorf("Clone dimension = %+v, want the parameter's byte length", dimension)
	}
	// The guard reads the predeclared nil even though the destination is the empty
	// literal, so the bound states that precondition too.
	if shadow := strings.Join(bound.Assumptions, " | "); !strings.Contains(shadow, "predeclared nil") {
		t.Errorf("the guarded bound does not carry the nil shadow:\n%s", shadow)
	}
	// The declaration is the one target that may state both paths, because one
	// invocation takes exactly one of them, and its evidence is what carries the
	// nil exit and the setup an empty non-nil argument still pays.
	for _, phrase := range []string{"nil guard", "constant time", "every other argument", "one invocation takes"} {
		if !strings.Contains(declaration.Reason, phrase) {
			t.Errorf("the declaration reason does not state %q:\n%s", phrase, declaration.Reason)
		}
	}
	text := strings.Join(declaration.Time.Evidence, " ")
	for _, phrase := range []string{"leaves in constant time", "exactly those n bytes",
		"empty non-nil argument still pays", "the caller declares no loop",
		"only when the append completes successfully"} {
		if !strings.Contains(text, phrase) {
			t.Errorf("the declaration evidence does not state %q:\n%s", phrase, text)
		}
	}
	// The return and the call sit on the fall-through alone, so neither may claim
	// the guard's exit and both have to say which executions they describe.
	for _, tc := range []struct{ anchor, phrase string }{
		{"return append", "argument is not nil"},
		{"append([]byte{}, data...)", "guard falls through"},
	} {
		result := resultAt(t, report, src, tc.anchor)
		if got := describeBound(result); got != "Θ(1 + n)/conditional" {
			t.Errorf("the target at %q reports %s, want the conditional linear bound\n  reason: %s",
				tc.anchor, got, result.Reason)
		}
		if !strings.Contains(result.Reason, tc.phrase) {
			t.Errorf("the target at %q does not state %q:\n%s", tc.anchor, tc.phrase, result.Reason)
		}
		// The copy is charged only on the executions that reach it, so neither may
		// claim the guard's exit or an unconditional invocation cost.
		for _, phrase := range []string{"constant time", "one invocation", "each invocation"} {
			if strings.Contains(result.Reason, phrase) {
				t.Errorf("the target at %q states %q, which its branch does not earn:\n%s",
					tc.anchor, phrase, result.Reason)
			}
		}
	}
	// The guard's own statements run no append, so no result on them carries the
	// family's precondition: the two statements of the guard keep their own unknown
	// causes and state no copy.
	for _, anchor := range []string{"if data == nil", "return nil"} {
		result := resultAt(t, report, src, anchor)
		if got := describeBound(result); got != boundUnknown {
			t.Errorf("the guard's %q reports %s, want %s\n  reason: %s", anchor, got, boundUnknown, result.Reason)
		}
		if strings.Contains(strings.Join(result.Time.Assumptions, " | "), appendCloneBuiltIn) {
			t.Errorf("the guard's %q carries the append proof:\n%s", anchor, dumpResults(report))
		}
	}
	if declaration.Space == nil || !declaration.Space.Supported() {
		t.Fatalf("Clone states no supported storage record:\n%s", dumpResults(report))
	}
	if declaration.Space.Total != nil || declaration.Space.Stack != nil {
		t.Error("the guarded record states a total or a stack measure")
	}
	// The guard reads the predeclared nil, so the record states that precondition
	// even though the destination is the empty literal.
	joined := strings.Join(declaration.Space.Output.Assumptions, " | ")
	if !strings.Contains(joined, "predeclared nil") {
		t.Errorf("the guarded record does not carry the nil shadow:\n%s", joined)
	}
	if declaration.Space.Output.Expression != "n" {
		t.Errorf("the guarded record's output = %q, want the byte length", declaration.Space.Output.Expression)
	}
}

// TestAppendCloneSameBodyControl keeps the claims on the declaration: the file
// holds one supported declaration and two refusals whose bodies are the
// identical text, so only what the declaration says decides the bound. The
// blank name and the defined parameter keep their unknown costs, and the
// supported sibling keeps its conditional linear bound.
func TestAppendCloneSameBodyControl(t *testing.T) {
	const body = "return append([]byte(nil), data...)"
	src := decl(
		"type Bytes []byte",
		"func Snapshot(data []byte) []byte { "+body+" }",
		"func _(data []byte) []byte { "+body+" }",
		"func Shaped(data Bytes) []byte { "+body+" }",
	)
	checkFixtureClean(t, src)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	supported := declarationOf(t, report, "Snapshot")
	if got := describeBound(supported); got != "Θ(1 + n)/conditional" {
		t.Errorf("Snapshot reports %s, want the conditional linear bound\n  reason: %s", got, supported.Reason)
	}
	if dim := supported.Time.Dimension; dim != (analysis.Dimension{
		Name: "data", Symbol: "n", Definition: "n = len(data) in bytes",
	}) {
		t.Errorf("Snapshot dimension = %+v, want the parameter's byte length", dim)
	}
	for _, name := range []string{"_", "Shaped"} {
		if got := describeBound(declarationOf(t, report, name)); got != boundUnknown {
			t.Errorf("%s reports %s, want %s", name, got, boundUnknown)
		}
	}
}

// TestAppendCloneStringSameBodyControl keeps the string claims on the
// declaration: the file holds one supported declaration and two refusals whose
// bodies are the identical text, so only what the declaration says decides the
// bound. The blank name and the aliased parameter keep their unknown costs, and
// the supported sibling keeps its conditional linear bound over len(s).
func TestAppendCloneStringSameBodyControl(t *testing.T) {
	const body = "return append([]byte(nil), s...)"
	src := decl(
		"type Alias = string",
		"func Copy(s string) []byte { "+body+" }",
		"func _(s string) []byte { "+body+" }",
		"func Aliased(s Alias) []byte { "+body+" }",
	)
	checkFixtureClean(t, src)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	supported := declarationOf(t, report, "Copy")
	if got := describeBound(supported); got != "Θ(1 + n)/conditional" {
		t.Errorf("Copy reports %s, want the conditional linear bound\n  reason: %s", got, supported.Reason)
	}
	if dim := supported.Time.Dimension; dim != (analysis.Dimension{
		Name: "s", Symbol: "n", Definition: "n = len(s) in bytes",
	}) {
		t.Errorf("Copy dimension = %+v, want the parameter's byte length", dim)
	}
	for _, name := range []string{"_", "Aliased"} {
		if got := describeBound(declarationOf(t, report, name)); got != boundUnknown {
			t.Errorf("%s reports %s, want %s", name, got, boundUnknown)
		}
	}
}

// TestAppendCloneRefusesIllTyped isolates the malformed input: the operand of
// the spread is undefined, so the checker reports a problem and the declaration
// keeps its unknown cost even though the rest of the shape alone looks
// supported.
func TestAppendCloneRefusesIllTyped(t *testing.T) {
	checkGuardIllTyped(t, decl("func F(data []byte) []byte { return append([]byte(nil), missing...) }"), "F")
}
