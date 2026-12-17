package analysis

import "testing"

func TestCauseSetText(t *testing.T) {
	var causes causeSet
	for _, step := range []struct{ add, want string }{
		{"", ""},
		{"a", "a"},
		{"a", "a"},
		{"b", "a; b"},
		{"c", "a; b; and 1 more unsupported part"},
		{"a", "a; b; and 1 more unsupported part"},
		{"c", "a; b; and 2 more unsupported parts"},
	} {
		causes.addCause(step.add)
		if got := causes.text(); got != step.want {
			t.Fatalf("after adding %q, got %q, want %q", step.add, got, step.want)
		}
	}
}
