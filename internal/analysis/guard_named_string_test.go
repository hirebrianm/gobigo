package analysis_test

import "testing"

// definedLevel is the defined string type the fixtures in this file declare.
const definedLevel = "type Level string"

// TestGuardedDefinedStringReturns covers the guard rule over one locally
// defined string result across the shapes the rule admits.
func TestGuardedDefinedStringReturns(t *testing.T) {
	for _, tc := range []struct {
		name, function, src, want string
		assumptions               int
	}{
		{"a value receiver method", "Default", decl(definedLevel,
			`const Basic Level = "basic"`,
			`func (l Level) Default() Level { if l == "" { return Basic }; return l }`,
		), establishedBound, 0},
		{"a literal arm", "OrDefault", decl(definedLevel,
			`func OrDefault(l Level) Level { if l == "" { return "none" }; return l }`,
		), establishedBound, 0},
		{"a typed constant arm", "OrDefault", decl(definedLevel,
			`const Basic Level = "basic"`,
			`func OrDefault(l Level) Level { if l == "" { return Basic }; return l }`,
		), establishedBound, 0},
		{"an aliased parameter", "OrDefault", decl(definedLevel, "type Text = Level",
			`func OrDefault(t Text) Level { if t == "" { return "none" }; return t }`,
		), establishedBound, 0},
		{"a type over another", "OrDefault", decl(definedLevel, "type Label Level",
			`func OrDefault(l Label) Label { if l == "" { return "none" }; return l }`,
		), establishedBound, 0},
		{"a field behind a pointer receiver", "Name", decl(definedLevel, "type Row struct{ name Level }",
			`func (r *Row) Name() Level { if r.name == "" { return "unset" }; return r.name }`,
		), establishedBound, 0},
		{"a defined result beside a flag", "Present", decl(definedLevel,
			`func Present(l Level) (Level, bool) { if l == "" { return "", false }; return l, true }`,
		), establishedBound, 0},
		{"a defined result beside a built-in string", "Both", decl(definedLevel,
			`func Both(l Level, s string) (Level, string) { if l == "" { return "", "" }; return l, s }`,
		), establishedBound, 0},
		{"a guard chain", "Pick", decl(definedLevel,
			`const Basic Level = "basic"`, `const Other Level = "other"`,
			`func Pick(l Level) Level { if l == "" { return Basic }; if l == "x" { return Other }; return l }`,
		), establishedBound, 0},
		{"a substring view", "Head", decl(definedLevel,
			`func Head(l Level) Level { if l == "" { return "" }; return l[:1] }`,
		), establishedBound, 0},
		{"a length assumption", "Trimmed", decl(definedLevel,
			`func Trimmed(l Level) Level { if len(l) == 0 { return "" }; return l }`,
		), conditionalBound, 1},
		{"an indexed read of a defined element", "First", decl(definedLevel,
			`func First(ls []Level) Level { if len(ls) == 0 { return "" }; return ls[0] }`,
		), conditionalBound, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardReturn(t, tc.src, tc.function, tc.want, tc.assumptions)
		})
	}
}

// TestGuardedDefinedStringReturnsRefusals covers the well-typed shapes the rule
// turns away. Each fixture keeps the guard the rule admits, so the refused part
// is the result spelling, the returned expression or the receiver.
func TestGuardedDefinedStringReturnsRefusals(t *testing.T) {
	for _, tc := range []struct{ name, function, src string }{
		{"an aliased result", "Present", decl("type Text = string",
			`func Present(s string) (Text, bool) { if s == "" { return "", false }; return s, true }`,
		)},
		{"an explicit conversion", "Wrap", decl(definedLevel,
			`func Wrap(s string) Level { if s == "" { return "" }; return Level(s) }`,
		)},
		{"a conversion to the built-in string", "Text", decl(definedLevel,
			`func Text(l Level) string { if l == "" { return "" }; return string(l) }`,
		)},
		{"two variable strings", "Both", decl(definedLevel,
			`func Both(a, b Level) Level { if a == b { return a }; return b }`,
		)},
		{"a concatenation", "Joined", decl(definedLevel,
			`func Joined(l Level) Level { if l == "" { return "" }; return l + "!" }`,
		)},
		{"a generic receiver", "Name", decl("type Box[T any] string",
			`func (b Box[T]) Name() string { if b == "" { return "x" }; return "y" }`,
		)},
		{"an instantiated generic result", "Name", decl("type Box[T any] string",
			`func Name(b Box[int]) Box[int] { if b == "" { return "" }; return b }`,
		)},
		{"an alias of the defined type", "Label", decl(definedLevel, "type Text = Level",
			`func Label(l Level) Text { if l == "" { return "" }; return l }`,
		)},
		{"a shadowed predeclared spelling", "Pick", decl("type int string",
			`func Pick(l int) int { if l == "" { return "" }; return l }`,
		)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardRefusal(t, tc.src, tc.function)
		})
	}
}

// TestGuardedDefinedStringIllTypedElement keeps the ill-typed element read: a
// built-in string element does not supply the defined Level, so the declaration
// is malformed, the type error is found first, and the bound stays unknown.
func TestGuardedDefinedStringIllTypedElement(t *testing.T) {
	checkGuardIllTyped(t, decl(definedLevel,
		`func First(ss []string, ok bool) Level { if !ok { return "" }; return ss[0] }`), "First")
}

// TestGuardedDefinedStringReturnsIllTyped covers malformed declarations: the
// type error is found first and the bound stays unknown.
func TestGuardedDefinedStringReturnsIllTyped(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"a built-in string where a defined type is declared", decl(definedLevel,
			`func Bad(s string) Level { if s == "" { return "" }; return s }`)},
		{"an arm of another type", decl(definedLevel,
			`func Bad(l Level) Level { if l == "" { return 0 }; return l }`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardIllTyped(t, tc.src, "Bad")
		})
	}
}

// TestGuardedDefinedStringEvidence checks what the proof of a defined string
// result says: the fixed-size descriptor every return copies, and no claim of
// a scalar, a predeclared type or an allocation.
func TestGuardedDefinedStringEvidence(t *testing.T) {
	src := decl(definedLevel, `const Basic Level = "basic"`,
		`func (l Level) Default() Level { if l == "" { return Basic }; return l }`)
	checkGuardProof(t, src, "Default",
		[]string{"fixed-size string descriptor", "one boolean condition", "Θ(1)"},
		[]string{"scalar", "predeclared", "built-in", "allocat"})
}

// TestGuardedDefinedStringKeepsScope holds the line the declaration proof must
// not move: only the declaration covers the defined string return as a whole,
// while the guard keeps its standalone unknown and each return carries the local
// bound of its own rule. The literal return stays unknown because the result is
// not the predeclared string, and the variable return earns the variable return
// rule's bound.
func TestGuardedDefinedStringKeepsScope(t *testing.T) {
	src := decl(definedLevel, `func OrDefault(l Level) Level { if l == "" { return "none" }; return l }`)
	checkGuardScope(t, src, "OrDefault", establishedBound, "if l ==", `return "none"`)
	report, _ := analyzeSource(t, src)
	wantVariableReturn(t, report, src, "return l")
}
