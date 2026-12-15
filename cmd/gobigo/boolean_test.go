package main

import (
	"strings"
	"testing"
)

const booleanFile = `package demo

// Both reports whether a and b both hold.
func Both(a, b bool) bool {
	return a && b
}

// Either reports whether a or b holds.
func Either(a, b bool) bool {
	return a || b
}
`

func TestCheckPassesBooleanPredicates(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": booleanFile})
	before := snapshotTree(t, root)

	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")
	if code != exitSuccess {
		t.Errorf("code = %d, want %d\nstdout: %s\nstderr: %s", code, exitSuccess, stdout, stderr)
	}
	flat := flatten(stdout)
	for _, want := range []string{"outcome: pass", "2 within", "0 over", "0 inconclusive"} {
		if !strings.Contains(flat, want) {
			t.Errorf("check does not report %q:\n%s", want, stdout)
		}
	}
	requireTreeUnchanged(t, root, before)
}

func TestAnnotateShowsBooleanPredicateBounds(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": booleanFile})
	before := snapshotTree(t, root)

	stdout, stderr, code := execute(t, "annotate", "--dry-run", "demo.go")
	if code != exitSuccess {
		t.Errorf("code = %d, want %d\nstderr: %s", code, exitSuccess, stderr)
	}
	if strings.Count(stdout, "gobigo| Time: Θ(1)") != 2 {
		t.Errorf("expected two constant-time summaries:\n%s", stdout)
	}
	flat := flatten(stdout)
	for _, want := range []string{"Function: Both", "Function: Either", "Time: Θ(1)"} {
		if !strings.Contains(flat, want) {
			t.Errorf("the dry run does not plan %q:\n%s", want, stdout)
		}
	}
	requireTreeUnchanged(t, root, before)
}
