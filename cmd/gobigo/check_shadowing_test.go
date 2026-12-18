package main

import (
	"strings"
	"testing"
)

const shadowNames = "package demo\n\ntype int = string\n"
const shadowOps = "package demo\nfunc Join(a, b int) int { return a + b }\n"
const unaffected = "func Safe(int bool) bool { return !int }\n"

func TestCheckSelectedTypeConflict(t *testing.T) {
	root := workspace(t, map[string]string{"names.go": shadowNames, "ops.go": shadowOps + unaffected})
	before := snapshotTree(t, root)
	var first string
	for _, targets := range [][]string{{"ops.go", "names.go"}, {"names.go", "ops.go"}, {"."}, {"./...", "names.go", "."}} {
		stdout, stderr, code := execute(t, append([]string{"check", "--max-time=constant"}, targets...)...)
		if code != checkInconclusive || stderr != "" {
			t.Fatalf("%v: code %d, %s\n%s", targets, code, stderr, stdout)
		}
		if first != "" && first != stdout {
			t.Errorf("order changed output for %v", targets)
		}
		first = stdout
		for _, want := range []string{"ops.go: func Join, line 2: unknown", "predeclared type int", "names.go line 3",
			"ops.go: func Safe, line 3: Θ(1)", "1 within, 0 over, 1 inconclusive", "outcome: inconclusive"} {
			if !strings.Contains(flatten(stdout), want) {
				t.Errorf("%v missing %q:\n%s", targets, want, stdout)
			}
		}
	}
	stdout, stderr, code := execute(t, "check", "--max-time=constant", "ops.go")
	if code != exitSuccess || stderr != "" || !strings.Contains(stdout, "2 within") {
		t.Errorf("unselected sibling affected verdict: %d %s %s", code, stderr, stdout)
	}
	stdout, stderr, code = execute(t, "check", ".")
	if code != checkInconclusive || stderr != "" || !strings.Contains(flatten(stdout), "2 established") {
		t.Errorf("bare inventory changed: %d %s %s", code, stderr, stdout)
	}
	requireTreeUnchanged(t, root, before)
}

func TestCheckTypeConflictScope(t *testing.T) {
	const pre = "package demo\n"
	const partial = `package demo
func Join(a, b int) int {
 //gobigo:skip-check separate work
 x := a
 return x + b
}
`
	const skip = pre + "//gobigo:skip-check intentional work\nfunc Join(a,b int)int{return a+b}\n"
	const alias = pre + "type ID = int\nfunc Join(a,b ID)ID{return a+b}\n"
	const globals = pre + "var a,b int\nfunc Compare()bool{return a<b}\n"
	const linear = "func Sum(n int) int { c := 0; for range n { c++ }; return c }\n"
	for _, tt := range []struct {
		name  string
		files map[string]string
		code  int
		words []string
	}{
		{"Alias", map[string]string{"ops.go": alias, "names.go": shadowNames}, checkInconclusive, []string{"names.go line 3", "1 unknown"}},
		{"Globals", map[string]string{"ops.go": globals, "names.go": shadowNames}, checkInconclusive, []string{"names.go line 3", "1 unknown"}},
		{"Package", map[string]string{"ops.go": shadowOps, "names.go": "package other\ntype int string\n"}, exitSuccess, []string{"1 within"}},
		{"Directory", map[string]string{"ops.go": shadowOps, "sub/names.go": shadowNames}, exitSuccess, []string{"1 within"}},
		{"Local", map[string]string{"ops.go": shadowOps, "names.go": pre + "func Other(){type int=string}\n"},
			exitSuccess, []string{"func Join, line 2: Θ(1)", "func Other, line 2: Θ(1)", "2 within"}},
		{"LocalStringWork", map[string]string{"ops.go": shadowOps, "names.go": pre +
			"func Other(a,b string) string {type int=string;var x int=a;return x+b}\n"},
			checkInconclusive, []string{"func Join, line 2: Θ(1)", "func Other, line 2: unknown", "1 within", "1 inconclusive"}},
		{"Skipped", map[string]string{"ops.go": skip + unaffected, "names.go": shadowNames}, exitSuccess, []string{"intentional work", "1 within"}},
		{"Partial", map[string]string{"ops.go": partial, "names.go": shadowNames}, checkInconclusive, []string{"declaration bound unknown", "separate work", "line 5: unknown", "names.go line 3", "0 within, 0 over, 1 inconclusive"}},
		{"Over", map[string]string{"ops.go": shadowOps, "names.go": shadowNames, "other/loop.go": pre + linear}, checkNeedsImprovement, []string{"1 over", "names.go line 3", "outcome: needs improvement"}},
		{"Failure", map[string]string{"ops.go": shadowOps, "names.go": shadowNames, "bad.go": pre + "func bad("}, exitFailure, []string{"run failed", "names.go line 3"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := workspace(t, tt.files)
			before := snapshotTree(t, root)
			stdout, stderr, code := execute(t, "check", "--max-time=constant", "./...")
			if code != tt.code {
				t.Errorf("exit %d, want %d: %s %s", code, tt.code, stdout, stderr)
			}
			for _, word := range tt.words {
				if !strings.Contains(flatten(stdout), word) {
					t.Errorf("missing %q in %s", word, stdout)
				}
			}
			requireTreeUnchanged(t, root, before)
		})
	}
}

func TestCheckShadowOrder(t *testing.T) {
	root := workspace(t, map[string]string{
		"a.go":   "package demo\ntype string = []byte\n",
		"b.go":   "package demo\ntype int = uint64\n",
		"ops.go": "package demo\nfunc Both(n int,xs []string) bool { return n > 0 }\n",
	})
	before := snapshotTree(t, root)
	var previous string
	for _, targets := range [][]string{{"a.go", "b.go", "ops.go"}, {"ops.go", "b.go", "a.go"}} {
		stdout, _, code := execute(t, append([]string{"check", "--max-time=constant"}, targets...)...)
		flat := flatten(stdout)
		first, second := strings.Index(flat, "b.go line 2"), strings.Index(flat, "a.go line 2")
		if code != checkInconclusive || first < 0 || second <= first || (previous != "" && stdout != previous) {
			t.Fatalf("unexpected type order or outcome: %d %s", code, stdout)
		}
		previous = stdout
	}
	requireTreeUnchanged(t, root, before)
}
