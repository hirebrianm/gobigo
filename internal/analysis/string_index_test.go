package analysis_test

import "testing"

func TestReadStringByte(t *testing.T) {
	const header = "type Text string; type Row struct{ Label Text }"
	for _, tc := range []struct{ name, expr, want string }{
		{"variable", "s[i]", establishedBound},
		{"named type", "text[i]", establishedBound},
		{"field", "(row.Label)[i+1]", establishedBound},
		{"last byte", "s[len(s)-1]", conditionalBound},
		{"callback index", "s[next()]", boundUnknown},
		{"computed string", "(s+s)[i]", boundUnknown},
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

func TestStringByteIsNotWritable(t *testing.T) {
	for _, body := range []string{"s[i] = 0", "s[i]++"} {
		src := decl("func Write(s string,i int){" + body + "}")
		report, _ := analyzeSource(t, src)
		if !report.IllTyped {
			t.Fatalf("expected a type error for %s", body)
		}
		if resultAt(t, report, src, body).Time.Supported() || declarationOf(t, report, "Write").Time.Supported() {
			t.Errorf("accepted an invalid string store: %s", body)
		}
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
