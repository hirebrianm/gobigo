package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

const palindromeSource = `package demo
func Mirror(text string) bool {
 for left,right:=0,len(text)-1;left<right;left,right=left+1,right-1 {
  if text[left]!=text[right] {return false}
 }
 return true
}
`

func TestPalindromeCases(t *testing.T) {
	for _, tc := range []struct{ src, param, symbol string }{
		{palindromeSource, "text", "n"},
		{strings.NewReplacer("text", "n", "left", "m", "right", "N").Replace(palindromeSource), "n", "M"},
	} {
		report, _ := analyzeSource(t, tc.src)
		fn := resultAt(t, report, tc.src, "func Mirror")
		pair := fn.Cases()
		if report.IllTyped || pair == nil || pair.Strategy != analysis.SearchPalindrome || fn.Time.Supported() ||
			pair.Certainty != analysis.CertaintyConditional || len(pair.Assumptions) != 1 || pair.Assumptions[0] != scanLenPrecondition ||
			pair.Size.Definition != tc.symbol+" = len("+tc.param+") in bytes" ||
			pair.Best.Expression != "1" || pair.Worst.Expression != "1 + "+tc.symbol {
			t.Fatalf("unexpected palindrome cases: %s", dumpResults(report))
		}
		evidence := strings.Join(pair.Worst.Evidence, " ")
		if !strings.Contains(evidence, "floor("+tc.symbol+"/2)") || !strings.Contains(evidence, "bytes") {
			t.Errorf("unexpected byte comparison count: %s", evidence)
		}
		for _, r := range report.Results {
			if r.Target != fn.Target && r.Search != nil {
				t.Errorf("search cases on %v", r.Kind)
			}
		}
		forged := *pair
		forged.Size.Definition = strings.TrimSuffix(pair.Size.Definition, " in bytes")
		if forged.Valid() {
			t.Error("accepted missing byte unit")
		}
		forged = *pair
		forged.Certainty = analysis.CertaintyEstablished
		forged.Assumptions = nil
		if forged.Valid() {
			t.Error("accepted missing length assumption")
		}
	}
}

func TestPalindromeRefusals(t *testing.T) {
	const extras = "package demo\nvar alt string\nvar k int\ntype Host int\ntype Alias = string\n"
	for _, c := range []struct{ old, new string }{
		{"text string", "text []byte"},
		{"text string", "text Alias"},
		{"func Mirror", "func (x Host) Mirror"},
		{"func Mirror", "func Mirror[T any]"},
		{"text string", "text string, k int"},
		{"if text[left]", "if k:=left; text[k]"},
		{"len(text)-1", "len(text)"},
		{"len(text)-1", "len(alt)-1"},
		{"left<right", "left<=right"},
		{"left,right=left+1,right-1", "left++"},
		{"left,right=", "right,left="},
		{"left+1", "left+2"},
		{"left+1", "left-1"},
		{"left+1", "k+1"},
		{"right-1", "right+1"},
		{"right-1", "right-2"},
		{"right-1", "k-1"},
		{"!=", "=="},
		{"text[right]", "alt[right]"},
		{"text[left]", "text[right]"},
		{"return false", "return true"},
		{"return true", "return false"},
		{"package demo", "package demo\nconst false = true"},
		{"package demo", "package demo\nconst true = false"},
		{"package demo", "package demo\ntype bool interface{}"},
		{"package demo", "package demo\nfunc len(string) int{return 4}"},
		{") bool {", ") (ok bool) {"},
	} {
		src := strings.Replace(palindromeSource, c.old, c.new, 1)
		checkNoSearch(t, strings.Replace(src, "package demo", extras, 1))
	}
	// An ordinary two-variable initializer may end in a call.
	checkNoSearch(t, "package demo\nfunc Equal(s string)bool{i,j:=0,len(s);same:=i==j;return same}")
}
