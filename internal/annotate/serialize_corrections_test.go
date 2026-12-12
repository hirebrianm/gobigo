package annotate_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// These tests reproduce and pin the serializer defects found by independent
// architectural review of M1.3B. Each fixture is constructed independently of the
// implementation, and the assertions are written against the grammar and the
// ownership validator rather than against the serializer's own output.

// scopedValue is long enough that automatic wrapping would split it, which is
// what exposed the scope-qualifier defect: a wrapped field line lost the scope
// qualifier the ownership validator requires on the field line itself.
const scopedValue = "the number of times the inner loop body executes across every input considered (total)"

// TestSerializeRejectsLabelOutsideVocabulary pins the defect where the serializer
// concatenated the caller's label and value before validating the result. A label
// that is not in the canonical vocabulary but contains a colon was re-read as
// part of a value, because the split lands on the first colon it finds, so
// "Time: injected" serialized as a valid Time field.
func TestSerializeRejectsLabelOutsideVocabulary(t *testing.T) {
	cases := []struct {
		name  string
		block bool
	}{
		{"block", true},
		{"compact", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := annotate.Serialize(annotate.Annotation{
				Block:  tc.block,
				Fields: []annotate.Field{field("Time: injected", "O(1)")},
			})
			if err == nil {
				t.Errorf("Serialize accepted the label %q, which is not in the canonical vocabulary", "Time: injected")
			}
		})
	}

	// A label that is simply unknown is rejected in both forms as well.
	for _, block := range []bool{true, false} {
		_, err := annotate.Serialize(annotate.Annotation{
			Block:  block,
			Fields: []annotate.Field{field("Duration", "O(1)")},
		})
		if err == nil {
			t.Errorf("Serialize accepted the unknown label %q", "Duration")
		}
	}
}

// TestSerializeRejectsNewlineInLabel pins the defect where a label carrying a
// newline broke the physical line the field is rendered on and injected a comment
// the caller never supplied.
func TestSerializeRejectsNewlineInLabel(t *testing.T) {
	label := "Time: x\n// gobigo notes"
	_, err := annotate.Serialize(annotate.Annotation{
		Block:  true,
		Fields: []annotate.Field{{Label: label, Value: "O(1)"}},
	})
	if err == nil {
		t.Fatalf("Serialize accepted a label carrying a newline")
	}
	if !strings.Contains(err.Error(), "newline") {
		t.Errorf("error does not explain the newline injection: %v", err)
	}
}

// TestSerializeRejectsNewlineAnywhere pins that no payload — label, value, or
// continuation — may carry a line break, in either form.
func TestSerializeRejectsNewlineAnywhere(t *testing.T) {
	cases := []struct {
		name string
		a    annotate.Annotation
	}{
		{"block label", annotate.Annotation{Block: true,
			Fields: []annotate.Field{{Label: "Time\n// gobigo:begin", Value: "O(1)"}}}},
		{"block value", annotate.Annotation{Block: true,
			Fields: []annotate.Field{field("Time", "O(1)\n// gobigo:begin")}}},
		{"block continuation", annotate.Annotation{Block: true,
			Fields: []annotate.Field{{Label: "Time", Value: "O(1)",
				Continuations: []string{"more\n// gobigo:begin"}}}}},
		{"compact label", annotate.Annotation{
			Fields: []annotate.Field{{Label: "Time\n// gobigo notes", Value: "O(1)"}}}},
		{"compact value", annotate.Annotation{
			Fields: []annotate.Field{field("Time", "O(1)\n// gobigo notes")}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lines, err := annotate.Serialize(tc.a)
			if err == nil {
				t.Fatalf("Serialize accepted a payload carrying a line break; produced %q", lines)
			}
			// No successful serialization may ever emit a line break: it would
			// end the owned line and start a line the validator never saw.
			for _, line := range lines {
				if strings.ContainsAny(line, "\n\r") {
					t.Errorf("serialized line carries a line break: %q", line)
				}
			}
		})
	}
}

// TestSerializeRejectsCompactSeparatorOwnership pins that a compact annotation
// requesting separator ownership is refused rather than silently dropped: a
// compact line is a single line and owns no separator.
func TestSerializeRejectsCompactSeparatorOwnership(t *testing.T) {
	_, err := annotate.Serialize(annotate.Annotation{
		Fields:    []annotate.Field{field("Time", "O(1)")},
		Separator: true,
	})
	if err == nil {
		t.Fatal("Serialize accepted a compact annotation requesting separator ownership")
	}
	if !strings.Contains(err.Error(), "separator") {
		t.Errorf("error does not explain the separator refusal: %v", err)
	}
}

// TestSerializeKeepsScopeQualifierOnFieldLine pins that automatic wrapping never
// moves a required scope qualifier off the field line. The ownership validator
// reads the qualifier from the field line itself, so a wrapped scoped field
// states no valid field and the whole block becomes malformed.
func TestSerializeKeepsScopeQualifierOnFieldLine(t *testing.T) {
	lines, err := annotate.Serialize(annotate.Annotation{
		Block:  true,
		Fields: []annotate.Field{field("Iterations", scopedValue)},
	})
	if err != nil {
		t.Fatalf("Serialize: %v", err)
	}
	if len(lines) != 3 {
		t.Fatalf("a scoped field must be emitted on one field line; got %d lines: %q", len(lines), lines)
	}
	if !strings.Contains(lines[1], "(total)") {
		t.Errorf("the scope qualifier left the field line: %q", lines[1])
	}
	// The whole serialized annotation must be recognized as owned.
	requireAllOwned(t, embedInFunction(lines))
}

// TestSerializedAnnotationsAreAlwaysOwned sweeps adversarial annotations through
// Serialize and asserts every emitted line is classified owned by the ownership
// validator. Serialization that the validator would reject is a defect, so this
// is the invariant the serializer must never break.
func TestSerializedAnnotationsAreAlwaysOwned(t *testing.T) {
	annotations := []annotate.Annotation{
		{Fields: []annotate.Field{field("Time", "O(1)")}},
		{Fields: []annotate.Field{field("Time", "O(n log n)"), field("Additional space", "O(1)")}},
		{Block: true, Fields: []annotate.Field{field("Iterations", scopedValue)}},
		{Block: true, Fields: []annotate.Field{field("Evaluations", "the number of evaluations performed (per execution)")}},
		{Block: true, Fields: []annotate.Field{field("Subexpression", "n"), field("Subexpression", "m")}},
		{Block: true, Fields: []annotate.Field{field("Time", strings.Repeat("word ", 30)+"O(1)")}},
		{Block: true, Fields: []annotate.Field{{Label: "Time", Value: "O(1)",
			Continuations: []string{"a continuation", "another"}}}},
	}
	for i, a := range annotations {
		lines, err := annotate.Serialize(a)
		if err != nil {
			t.Errorf("annotation %d: Serialize: %v", i, err)
			continue
		}
		requireAllOwned(t, embedInFunction(lines))
	}
}

// embedInFunction places serialized annotation lines inside a function body so
// the ownership validator can classify them, and appends the blank line an
// end:sep marker's separator must have.
func embedInFunction(lines []string) string {
	var b strings.Builder
	b.WriteString("package p\n\nfunc F() {\n")
	separator := false
	for _, line := range lines {
		b.WriteString("\t")
		b.WriteString(line)
		b.WriteByte('\n')
		if line == "// gobigo:end:sep" {
			separator = true
		}
	}
	if separator {
		b.WriteByte('\n')
	}
	b.WriteString("}\n")
	return b.String()
}

// requireAllOwned fails the test unless every annotation-like comment in the
// source is classified owned, so a line the serializer emitted but the validator
// rejects is caught here rather than at insertion time.
func requireAllOwned(t *testing.T, src string) {
	t.Helper()
	snap, file := discoverOne(t, src)
	requireParsed(t, file)
	ownership := annotate.Discover([]source.Snapshot{snap}, []syntax.File{file})
	if len(ownership) != 1 {
		t.Fatalf("Discover returned %d results, want 1", len(ownership))
	}
	if ownership[0].Reason != "" {
		t.Fatalf("snapshot is not eligible: %s", ownership[0].Reason)
	}
	for _, f := range ownership[0].Findings {
		if f.Class != annotate.ClassOwned {
			t.Errorf("finding classified %v, want owned: %s (line %d)\nsource:\n%s",
				f.Class, f.Message, f.Position.Line, src)
		}
	}
}
