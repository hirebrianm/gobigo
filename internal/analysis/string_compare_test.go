package analysis_test

import (
	"strings"
	"testing"
)

func TestStringLiteralComparison(t *testing.T) {
	const types = "type Word string; type Entry struct{ Key Word }; const tag = \"tag\""
	for _, tc := range []struct{ expr, want string }{
		{`s == ""`, establishedBound},
		{`"approval-marker" != s`, establishedBound},
		{`(row.Key) == ("界")`, establishedBound},
		{"word != `raw`", establishedBound},
		{`s == other`, boundUnknown},
		{`s == tag`, boundUnknown},
		{`s < "b"`, boundUnknown},
		{`s + other == "x"`, boundUnknown},
		{`load() == "x"`, boundUnknown},
		{`values[0] == "x"`, boundUnknown},
		{`v == "x"`, boundUnknown},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			src := decl(types, "func Equal(s,other string,word Word,row *Entry,values []string,v any,load func()string)bool{return "+tc.expr+"}")
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v", report.TypeErrors)
			}
			for _, anchor := range []string{"func Equal", "return " + tc.expr, tc.expr} {
				r := resultAt(t, report, src, anchor)
				if got := describeBound(r); got != tc.want {
					t.Errorf("%s = %s, want %s (%s)", anchor, got, tc.want, r.Reason)
				}
				if strings.Contains(r.Reason+strings.Join(r.Time.Evidence, " "), "approval-marker") {
					t.Fatal("evidence repeats the literal")
				}
			}
		})
	}
}
