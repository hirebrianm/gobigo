package annotate_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
)

// The serialization tests below assert expected comment lines written out
// independently of the serializer, so a rendering the implementation invents —
// a wrong marker, a reordered field, a dropped continuation — fails here rather
// than passing because the serializer agreed with itself.

// TestSerializeCompact renders a compact statement annotation.
func TestSerializeCompact(t *testing.T) {
	got, err := annotate.Serialize(annotate.Annotation{
		Fields: []annotate.Field{
			{Label: "Time", Value: "Θ(1)"},
			{Label: "Additional space", Value: "Θ(1)"},
		},
	})
	if err != nil {
		t.Fatalf("Serialize: %v", err)
	}
	want := []string{"// gobigo Time: Θ(1) | Additional space: Θ(1)"}
	if !equalLines(got, want) {
		t.Errorf("lines =\n%q\nwant\n%q", got, want)
	}
}

// TestSerializeCompactSingleField renders a compact annotation with one field.
func TestSerializeCompactSingleField(t *testing.T) {
	got, err := annotate.Serialize(annotate.Annotation{
		Fields: []annotate.Field{{Label: "Time", Value: "unknown (opaque call)"}},
	})
	if err != nil {
		t.Fatalf("Serialize: %v", err)
	}
	want := []string{"// gobigo Time: unknown (opaque call)"}
	if !equalLines(got, want) {
		t.Errorf("lines =\n%q\nwant\n%q", got, want)
	}
}

// TestSerializeBlockSummary renders an expanded declaration summary closed by the
// separator form, which is what keeps a summary from becoming documentation.
func TestSerializeBlockSummary(t *testing.T) {
	got, err := annotate.Serialize(annotate.Annotation{
		Fields: []annotate.Field{
			{Label: "Function", Value: "Sum"},
			{Label: "Input size", Value: "n = len(values)"},
			{Label: "Time (worst)", Value: "Θ(n)"},
			{Label: "Iterations", Value: "n (total)"},
			{Label: "Additional space", Value: "Θ(1)"},
		},
		Block:     true,
		Separator: true,
	})
	if err != nil {
		t.Fatalf("Serialize: %v", err)
	}
	want := []string{
		"// gobigo:begin",
		"// gobigo| Function: Sum",
		"// gobigo| Input size: n = len(values)",
		"// gobigo| Time (worst): Θ(n)",
		"// gobigo| Iterations: n (total)",
		"// gobigo| Additional space: Θ(1)",
		"// gobigo:end:sep",
	}
	if !equalLines(got, want) {
		t.Errorf("lines =\n%q\nwant\n%q", got, want)
	}
}

// TestSerializeBlockStatement renders an expanded statement annotation closed by
// the plain end form: a statement block declares no separator.
func TestSerializeBlockStatement(t *testing.T) {
	got, err := annotate.Serialize(annotate.Annotation{
		Fields: []annotate.Field{
			{Label: "Subexpression", Value: "f(x)"},
			{Label: "Subexpression", Value: "g(y)"},
		},
		Block: true,
	})
	if err != nil {
		t.Fatalf("Serialize: %v", err)
	}
	want := []string{
		"// gobigo:begin",
		"// gobigo| Subexpression: f(x)",
		"// gobigo| Subexpression: g(y)",
		"// gobigo:end",
	}
	if !equalLines(got, want) {
		t.Errorf("lines =\n%q\nwant\n%q", got, want)
	}
}

// TestSerializeCanonicalOrder verifies that fields are rendered in the canonical
// order of section 2.8 no matter the order they were supplied in.
func TestSerializeCanonicalOrder(t *testing.T) {
	// Supplied out of order: space before time, time before the symbol.
	got, err := annotate.Serialize(annotate.Annotation{
		Fields: []annotate.Field{
			{Label: "Additional space", Value: "Θ(1)"},
			{Label: "Time", Value: "Θ(n)"},
			{Label: "Function", Value: "F"},
			{Label: "Input size", Value: "n = len(values)"},
		},
		Block: true,
	})
	if err != nil {
		t.Fatalf("Serialize: %v", err)
	}
	want := []string{
		"// gobigo:begin",
		"// gobigo| Function: F",
		"// gobigo| Input size: n = len(values)",
		"// gobigo| Time: Θ(n)",
		"// gobigo| Additional space: Θ(1)",
		"// gobigo:end",
	}
	if !equalLines(got, want) {
		t.Errorf("lines =\n%q\nwant\n%q", got, want)
	}
}

// TestSerializeSubexpressionGroups verifies that repeated Subexpression fields
// each start a group, that a group's caller-supplied continuations are emitted
// after its field line, and that group order is preserved.
func TestSerializeSubexpressionGroups(t *testing.T) {
	got, err := annotate.Serialize(annotate.Annotation{
		Fields: []annotate.Field{
			{
				Label:         "Subexpression",
				Value:         "f(x)",
				Continuations: []string{"Local time: Θ(1)", "Cumulative time: Θ(n)"},
			},
			{
				Label:         "Subexpression",
				Value:         "g(y)",
				Continuations: []string{"Local time: Θ(m)"},
			},
		},
		Block: true,
	})
	if err != nil {
		t.Fatalf("Serialize: %v", err)
	}
	want := []string{
		"// gobigo:begin",
		"// gobigo| Subexpression: f(x)",
		"// gobigo+ Local time: Θ(1)",
		"// gobigo+ Cumulative time: Θ(n)",
		"// gobigo| Subexpression: g(y)",
		"// gobigo+ Local time: Θ(m)",
		"// gobigo:end",
	}
	if !equalLines(got, want) {
		t.Errorf("lines =\n%q\nwant\n%q", got, want)
	}
}

// TestSerializeMultilineExplanation verifies that an overflowing value is wrapped
// into owned continuation lines, and that the field line's payload joined with
// its continuations by a single space recovers the original value (S2, GRM-6).
func TestSerializeMultilineExplanation(t *testing.T) {
	value := "the range loop visits every element of the input exactly once and " +
		"performs constant work on each element so the whole traversal scales linearly"
	got, err := annotate.Serialize(annotate.Annotation{
		Fields: []annotate.Field{{Label: "Reason", Value: value}},
		Block:  true,
	})
	if err != nil {
		t.Fatalf("Serialize: %v", err)
	}
	if len(got) < 3 {
		t.Fatalf("a long value should wrap into a field line and continuations, got %d lines: %q", len(got), got)
	}
	if got[0] != "// gobigo:begin" || got[len(got)-1] != "// gobigo:end" {
		t.Errorf("block delimiters missing: %q", got)
	}
	// The field line carries the label and the first chunk; continuations carry
	// the rest. Joining them with a single space recovers the value exactly.
	field := strings.TrimPrefix(got[1], "// gobigo| Reason: ")
	var parts []string
	parts = append(parts, field)
	for _, line := range got[2 : len(got)-1] {
		if !strings.HasPrefix(line, "// gobigo+ ") {
			t.Fatalf("continuation line %q does not carry the continuation marker", line)
		}
		parts = append(parts, strings.TrimPrefix(line, "// gobigo+ "))
	}
	if recovered := strings.Join(parts, " "); recovered != value {
		t.Errorf("recovered = %q, want %q", recovered, value)
	}
	for _, line := range got {
		if strings.HasSuffix(line, " ") || strings.HasSuffix(line, "\t") {
			t.Errorf("generated line %q carries trailing whitespace", line)
		}
	}
}

// TestSerializeUnknownValues verifies that explicit unknown results render
// verbatim and are never replaced by an invented bound.
func TestSerializeUnknownValues(t *testing.T) {
	got, err := annotate.Serialize(annotate.Annotation{
		Fields: []annotate.Field{
			{Label: "Time", Value: "unknown (opaque call)"},
			{Label: "Time (worst)", Value: "unknown (no language-guaranteed bound)"},
		},
	})
	if err != nil {
		t.Fatalf("Serialize: %v", err)
	}
	want := []string{"// gobigo Time: unknown (opaque call) | Time (worst): unknown (no language-guaranteed bound)"}
	if !equalLines(got, want) {
		t.Errorf("lines =\n%q\nwant\n%q", got, want)
	}
}

// TestSerializeRejects verifies that unsupported fields and invalid payloads are
// refused with actionable diagnostics rather than rendered.
func TestSerializeRejects(t *testing.T) {
	tests := []struct {
		name       string
		annotation annotate.Annotation
		wantSubstr string
	}{
		{
			name:       "no fields",
			annotation: annotate.Annotation{Block: true},
			wantSubstr: "no fields",
		},
		{
			name: "unknown label",
			annotation: annotate.Annotation{
				Fields: []annotate.Field{{Label: "Wibble", Value: "x"}},
			},
			wantSubstr: "not in the canonical vocabulary",
		},
		{
			name: "empty value",
			annotation: annotate.Annotation{
				Fields: []annotate.Field{{Label: "Time", Value: ""}},
			},
			wantSubstr: "Time",
		},
		{
			name: "value with leading whitespace",
			annotation: annotate.Annotation{
				Fields: []annotate.Field{{Label: "Time", Value: " Θ(1)"}},
			},
			wantSubstr: "leading or trailing whitespace",
		},
		{
			name: "count field missing scope qualifier",
			annotation: annotate.Annotation{
				Fields: []annotate.Field{{Label: "Iterations", Value: "n"}},
			},
			wantSubstr: "scope qualifier",
		},
		{
			name: "block-only field in compact form",
			annotation: annotate.Annotation{
				Fields: []annotate.Field{{Label: "Function", Value: "F"}},
			},
			wantSubstr: "block form only",
		},
		{
			name: "duplicate nonrepeatable field",
			annotation: annotate.Annotation{
				Fields: []annotate.Field{
					{Label: "Time", Value: "Θ(1)"},
					{Label: "Time", Value: "Θ(n)"},
				},
			},
			wantSubstr: "repeated",
		},
		{
			name: "Function and Method together",
			annotation: annotate.Annotation{
				Fields: []annotate.Field{
					{Label: "Function", Value: "F"},
					{Label: "Method", Value: "G"},
				},
				Block: true,
			},
			wantSubstr: "alternative symbol labels",
		},
		{
			name: "compact value holds the field separator",
			annotation: annotate.Annotation{
				Fields: []annotate.Field{{Label: "Time", Value: "Θ(a | b)"}},
			},
			wantSubstr: "field separator",
		},
		{
			name: "value carries a newline",
			annotation: annotate.Annotation{
				Fields: []annotate.Field{{Label: "Reason", Value: "line one\nline two"}},
				Block:  true,
			},
			wantSubstr: "newline",
		},
		{
			name: "continuation carries a carriage return",
			annotation: annotate.Annotation{
				Fields: []annotate.Field{{
					Label:         "Reason",
					Value:         "prose",
					Continuations: []string{"more\rtext"},
				}},
				Block: true,
			},
			wantSubstr: "newline",
		},
		{
			name: "continuation in compact form",
			annotation: annotate.Annotation{
				Fields: []annotate.Field{{
					Label:         "Time",
					Value:         "Θ(1)",
					Continuations: []string{"more"},
				}},
			},
			wantSubstr: "compact form cannot render",
		},
		{
			name: "empty continuation",
			annotation: annotate.Annotation{
				Fields: []annotate.Field{{
					Label:         "Reason",
					Value:         "prose",
					Continuations: []string{""},
				}},
				Block: true,
			},
			wantSubstr: "leading or trailing whitespace",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := annotate.Serialize(tt.annotation)
			if err == nil {
				t.Fatalf("Serialize returned %q, want an error", got)
			}
			if !strings.Contains(err.Error(), tt.wantSubstr) {
				t.Errorf("error = %q, want it to contain %q", err.Error(), tt.wantSubstr)
			}
		})
	}
}

// TestSerializeDeterministic verifies that identical input always produces
// identical output, across repeated calls.
func TestSerializeDeterministic(t *testing.T) {
	a := annotate.Annotation{
		Fields: []annotate.Field{
			{Label: "Reason", Value: "the loop visits each element once"},
			{Label: "Function", Value: "F"},
			{Label: "Time", Value: "Θ(n)"},
			{Label: "Subexpression", Value: "f(x)", Continuations: []string{"Θ(1)"}},
		},
		Block:     true,
		Separator: true,
	}
	first, err := annotate.Serialize(a)
	if err != nil {
		t.Fatalf("Serialize: %v", err)
	}
	for range 5 {
		got, err := annotate.Serialize(a)
		if err != nil {
			t.Fatalf("Serialize: %v", err)
		}
		if !equalLines(got, first) {
			t.Errorf("nondeterministic output:\n first %q\n got   %q", first, got)
		}
	}
}

// TestSerializedAnnotationsAreOwned verifies that every line Serialize produces
// is classified owned by the existing ownership validator, so serialization and
// ownership discovery read the same grammar (GRM-1).
func TestSerializedAnnotationsAreOwned(t *testing.T) {
	summary, err := annotate.Serialize(annotate.Annotation{
		Fields: []annotate.Field{
			{Label: "Function", Value: "F"},
			{Label: "Time", Value: "Θ(1)"},
			{Label: "Reason", Value: "the body performs constant work"},
		},
		Block:     true,
		Separator: true,
	})
	if err != nil {
		t.Fatalf("Serialize: %v", err)
	}
	compact, err := annotate.Serialize(annotate.Annotation{
		Fields: []annotate.Field{
			{Label: "Time", Value: "Θ(1)"},
			{Label: "Iterations", Value: "n (total)"},
		},
	})
	if err != nil {
		t.Fatalf("Serialize: %v", err)
	}

	var src strings.Builder
	src.WriteString("package demo\n\n")
	for _, line := range summary {
		src.WriteString(line + "\n")
	}
	src.WriteString("\nfunc F() {\n")
	for _, line := range compact {
		src.WriteString("\t" + line + "\n")
	}
	src.WriteString("\t_ = 0\n}\n")

	p := runPass(t, src.String())
	requireComplete(t, p)
	if got := countClass(p.ownership.Findings, annotate.ClassMalformed); got != 0 {
		t.Errorf("malformed findings = %d, want 0: %v", got, p.ownership.Findings)
	}
	if got := countClass(p.ownership.Findings, annotate.ClassNearMiss); got != 0 {
		t.Errorf("near-miss findings = %d, want 0: %v", got, p.ownership.Findings)
	}
	// One begin, three field lines, one end:sep for the summary; one compact line.
	if got := countClass(p.ownership.Findings, annotate.ClassOwned); got != 6 {
		t.Errorf("owned findings = %d, want 6: %v", got, p.ownership.Findings)
	}
}

// equalLines reports whether two line slices are identical.
func equalLines(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}
