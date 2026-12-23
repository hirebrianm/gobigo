package analysis_test

import "testing"

// TestReadStringByte covers the shapes of the indexed string.
//
// Reasoning: a read is one bounds-checked byte load, so every shape that names
// an available string — a variable, a field, a literal, a named constant of
// any string spelling — earns Θ(1) once the index qualifies. The index must
// carry a supported cost as well as a resolved integer type: over a fixed
// constant, a len index stays conditional on the len assumption and a call
// index stays unknown. A string that has to be computed, a call's result or
// an unbounded index stays unknown: the rule bounds the read, not the work of
// producing the string or the index.
func TestReadStringByte(t *testing.T) {
	const header = "type Text string; type Row struct{ Label Text }; " +
		"const digits = \"0123456789\"; const joined = \"ab\" + \"cd\"; " +
		"const table string = \"abc\"; type Digits string; const defined Digits = \"xyz\""
	for _, tc := range []struct{ name, expr, want string }{
		{"variable", "s[i]", establishedBound},
		{"named type", "text[i]", establishedBound},
		{"field", "(row.Label)[i+1]", establishedBound},
		{"string literal", `"01"[i]`, establishedBound},
		{"named untyped const", "digits[i]", establishedBound},
		{"concatenated const", "joined[i]", establishedBound},
		{"typed string const", "table[i]", establishedBound},
		{"defined string const", "defined[i]", establishedBound},
		{"parenthesized literal", `("ab")[i]`, establishedBound},
		{"parenthesized const", "(digits)[i]", establishedBound},
		{"last byte", "s[len(s)-1]", conditionalBound},
		{"callback index", "s[next()]", boundUnknown},
		{"constant with len index", "digits[len(s)-1]", conditionalBound},
		{"constant with callback index", "digits[next()]", boundUnknown},
		{"computed string", "(s+s)[i]", boundUnknown},
		{"inline concatenation", `("a" + "b")[i]`, boundUnknown},
		{"string from a call", "fetch()[i]", boundUnknown},
		{"string from a slice", "rows[0].Label[i]", boundUnknown},
		{"map lookup", "m[i]", boundUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(header, "func Read(s string, text Text, row *Row, i int, next func() int, "+
				"fetch func() string, rows []Row, m map[int]byte) byte { return "+tc.expr+" }")
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v", report.TypeErrors)
			}
			for _, anchor := range []string{"func Read", "return " + tc.expr} {
				result := resultAt(t, report, src, anchor)
				if got := describeBound(result); got != tc.want {
					t.Errorf("%s = %s, want %s (%s)", anchor, got, tc.want, result.Reason)
				}
			}
		})
	}
}

// TestStringByteRefusesInvalidOperands covers the two operands the checker
// recovers but the rule must still refuse.
//
// Reasoning: a malformed constant declaration can still yield a constant
// object with a string type, but the value it stores is not a string, so the
// fixed-operand test refuses it. An index the checker types as a non-integer
// fails the integer-index test. Both fixtures are intended errors, so the
// report keeps its type error while the return earns no bound, and the reason
// names the refused operand.
func TestStringByteRefusesInvalidOperands(t *testing.T) {
	for _, tc := range []struct{ name, src, anchor, reason string }{
		{"an invalid constant initializer",
			decl(`const Bad string = 123`, `func Read(i int) byte { return Bad[i] }`),
			"return Bad[i]", "existing string variable, field or constant"},
		{"an invalid index",
			decl(`func Read(s string, i bool) byte { return s[i] }`),
			"return s[i]", "non-integer index"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if !report.IllTyped {
				t.Fatalf("expected a type error for %s", tc.anchor)
			}
			wantUnknown(t, resultAt(t, report, tc.src, tc.anchor), tc.reason)
			if declarationOf(t, report, "Read").Time.Supported() {
				t.Errorf("Read claimed a bound around an invalid %s", tc.anchor)
			}
		})
	}
}

func TestStringByteIsNotWritable(t *testing.T) {
	for _, tc := range []struct{ name, src, anchor string }{
		{"parameter store", "func Write(s string,i int){s[i] = 0}", "s[i] = 0"},
		{"parameter increment", "func Write(s string,i int){s[i]++}", "s[i]++"},
		{"named constant store", `const table = "abc"; func Write(i int){table[i] = 0}`, "table[i] = 0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(tc.src)
			report, _ := analyzeSource(t, src)
			if !report.IllTyped {
				t.Fatalf("expected a type error for %s", tc.anchor)
			}
			if resultAt(t, report, src, tc.anchor).Time.Supported() || declarationOf(t, report, "Write").Time.Supported() {
				t.Errorf("accepted an invalid string store: %s", tc.anchor)
			}
		})
	}
}

func TestStringGuard(t *testing.T) {
	for _, tc := range []struct{ name, decls, want string }{
		{"length guard", "func First(s string) byte { if len(s)==0 {return 0};return s[0] }", conditionalBound},
		{"named string", "type label string; func First(s label, ok bool) byte { if ok {return 0};return s[0] }", establishedBound},
		{"literal equality", `func First(s string) byte { if s=="hello" {return 0};return s[0] }`, establishedBound},
		{"whole string equality", "func First(s, other string) byte { if s==other {return 0};return s[0] }", boundUnknown},
		{"callback in one arm", "var next func() int;func First(s string, ok bool) byte {if ok {return 0};return s[next()]}", boundUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(tc.decls)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v", report.TypeErrors)
			}
			if got := describeBound(declarationOf(t, report, "First")); got != tc.want {
				t.Errorf("function = %s, want %s", got, tc.want)
			}
		})
	}
}
