package annotate_test

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// TestStrippingPreservesEveryUnownedByte verifies that stripping removes only the
// owned lines and leaves every other byte exactly as it was.
//
// The expected bytes are written out per fixture. Source is never reformatted and
// never regenerated through an AST printer, so line endings of every style, a
// byte order mark, Unicode text, indentation, blank lines, trailing whitespace,
// and the final-newline state all survive verbatim.
func TestStrippingPreservesEveryUnownedByte(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "LF line endings",
			src: "package demo\n" +
				"\n" +
				"// gobigo Time: Θ(1)\n" +
				"func F() {}\n",
			want: "package demo\n" +
				"\n" +
				"func F() {}\n",
		},
		{
			name: "CRLF line endings",
			src: "package demo\r\n" +
				"\r\n" +
				"// gobigo Time: Θ(1)\r\n" +
				"func F() {}\r\n",
			want: "package demo\r\n" +
				"\r\n" +
				"func F() {}\r\n",
		},
		{
			name: "mixed line endings",
			src: "package demo\r\n" +
				"\n" +
				"// gobigo Time: Θ(1)\r\n" +
				"func F() {\n" +
				"\t// gobigo Time: Θ(1)\r\n" +
				"\tx := 1 // a trailing note\r\n" +
				"\t_ = x\n" +
				"}\r\n",
			want: "package demo\r\n" +
				"\n" +
				"func F() {\n" +
				"\tx := 1 // a trailing note\r\n" +
				"\t_ = x\n" +
				"}\r\n",
		},
		{
			name: "a byte order mark before the package clause",
			src: "\ufeffpackage demo\n" +
				"\n" +
				"// gobigo Time: Θ(1)\n" +
				"func F() {}\n",
			want: "\ufeffpackage demo\n" +
				"\n" +
				"func F() {}\n",
		},
		{
			name: "a byte order mark before an annotation on the first line",
			src: "\ufeff// gobigo Time: Θ(1)\n" +
				"package demo\n" +
				"\n" +
				"func F() {}\n",
			want: "\ufeffpackage demo\n" +
				"\n" +
				"func F() {}\n",
		},
		{
			name: "Unicode source and annotation text",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: Σ\n" +
				"// gobigo| Time: Θ(n)\n" +
				"// gobigo| Reason: 遍历每一个元素，常数时间 body\n" +
				"// gobigo:end\n" +
				"\n" +
				"func Σ(values []int) int {\n" +
				"\ttotal := 0\n" +
				"\tfor _, v := range values {\n" +
				"\t\ttotal += v\n" +
				"\t}\n" +
				"\treturn total\n" +
				"}\n",
			// The block declares no separator, so the blank line beneath it stays.
			want: "package demo\n" +
				"\n" +
				"\n" +
				"func Σ(values []int) int {\n" +
				"\ttotal := 0\n" +
				"\tfor _, v := range values {\n" +
				"\t\ttotal += v\n" +
				"\t}\n" +
				"\treturn total\n" +
				"}\n",
		},
		{
			name: "space indentation",
			src: "package demo\n" +
				"\n" +
				"func F() {\n" +
				"        // gobigo Time: Θ(1)\n" +
				"        x := 1\n" +
				"        _ = x\n" +
				"}\n",
			want: "package demo\n" +
				"\n" +
				"func F() {\n" +
				"        x := 1\n" +
				"        _ = x\n" +
				"}\n",
		},
		{
			name: "a missing final newline",
			src: "package demo\n" +
				"\n" +
				"// gobigo Time: Θ(1)\n" +
				"func F() {}",
			want: "package demo\n" +
				"\n" +
				"func F() {}",
		},
		{
			name: "a final annotation line with no terminating newline",
			src: "package demo\n" +
				"\n" +
				"func F() {\n" +
				"\tx := 1\n" +
				"\t_ = x\n" +
				"}\n" +
				"// gobigo Time: Θ(1)",
			want: "package demo\n" +
				"\n" +
				"func F() {\n" +
				"\tx := 1\n" +
				"\t_ = x\n" +
				"}\n",
		},
		{
			name: "trailing whitespace on unowned lines",
			src: "package demo   \n" +
				"\n" +
				"// gobigo Time: Θ(1)\n" +
				"func F() {\t\n" +
				"\tx := 1   \n" +
				"\t_ = x\n" +
				"}\n",
			want: "package demo   \n" +
				"\n" +
				"func F() {\t\n" +
				"\tx := 1   \n" +
				"\t_ = x\n" +
				"}\n",
		},
		{
			name: "blank lines above and below a block",
			src: "package demo\n" +
				"\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: F\n" +
				"// gobigo:end\n" +
				"\n" +
				"\n" +
				"func F() {}\n",
			want: "package demo\n" +
				"\n" +
				"\n" +
				"\n" +
				"\n" +
				"func F() {}\n",
		},
		{
			name: "multiple consecutive blank lines",
			src: "package demo\n" +
				"\n" +
				"\n" +
				"\n" +
				"// gobigo Time: Θ(1)\n" +
				"\n" +
				"\n" +
				"func F() {}\n",
			want: "package demo\n" +
				"\n" +
				"\n" +
				"\n" +
				"\n" +
				"\n" +
				"func F() {}\n",
		},
		{
			name: "annotations at every source position",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: F\n" +
				"// gobigo| Time: Θ(n)\n" +
				"// gobigo:end\n" +
				"\n" +
				"type T struct {\n" +
				"\t// gobigo Time: Θ(1)\n" +
				"\tField int\n" +
				"}\n" +
				"\n" +
				"func F(t T) int {\n" +
				"\t// gobigo Time: Θ(1)\n" +
				"\tx := t.Field\n" +
				"\tg := func() int {\n" +
				"\t\t// gobigo Time: Θ(1)\n" +
				"\t\treturn x\n" +
				"\t}\n" +
				"\tif x > 0 {\n" +
				"\t\t// gobigo Time: Θ(1)\n" +
				"\t\treturn g()\n" +
				"\t}\n" +
				"\t// gobigo Time: Θ(1)\n" +
				"\treturn 0\n" +
				"}\n",
			want: "package demo\n" +
				"\n" +
				"\n" +
				"type T struct {\n" +
				"\tField int\n" +
				"}\n" +
				"\n" +
				"func F(t T) int {\n" +
				"\tx := t.Field\n" +
				"\tg := func() int {\n" +
				"\t\treturn x\n" +
				"\t}\n" +
				"\tif x > 0 {\n" +
				"\t\treturn g()\n" +
				"\t}\n" +
				"\treturn 0\n" +
				"}\n",
		},
		{
			name: "a block that closes the final line of a file",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: F\n" +
				"// gobigo| Time: Θ(1)\n" +
				"// gobigo:end",
			want: "package demo\n" +
				"\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			snapshots := []source.Snapshot{snapshot(syntheticPath, tt.src)}
			before := append([]byte(nil), snapshots[0].Data...)

			p := runPassAll(t, snapshots...)
			requireComplete(t, p)
			requireStripped(t, p, tt.want)
			requireSameTokens(t, p)
			requireValidRemovals(t, p)
			requireOnlyAnnotationLinesRemoved(t, p)

			if !bytes.Equal(before, snapshots[0].Data) {
				t.Errorf("the input snapshot was mutated:\n got %q\nwant %q", snapshots[0].Data, before)
			}
		})
	}
}

// TestStripNeverMutatesTheInputSnapshot verifies that the bytes a caller handed
// in are untouched, and that the returned result never aliases them.
func TestStripNeverMutatesTheInputSnapshot(t *testing.T) {
	const src = "package demo\n" +
		"\n" +
		"// gobigo:begin\n" +
		"// gobigo| Function: F\n" +
		"// gobigo:end\n" +
		"\n" +
		"func F() {}\n"

	snapshots := []source.Snapshot{snapshot(syntheticPath, src)}
	before := append([]byte(nil), snapshots[0].Data...)

	results := annotate.Strip(snapshots, syntax.Discover(snapshots))
	if len(results) != 1 {
		t.Fatalf("Strip returned %d results, want 1", len(results))
	}

	if !bytes.Equal(before, snapshots[0].Data) {
		t.Errorf("the input snapshot was mutated:\n got %q\nwant %q", snapshots[0].Data, before)
	}
	if &results[0].Data[0] == &snapshots[0].Data[0] {
		t.Error("the result aliases the input snapshot")
	}

	// The result belongs to the caller: changing it must not reach the input.
	results[0].Data[0] = 'X'
	if snapshots[0].Data[0] != 'p' {
		t.Errorf("modifying the result changed the input: %q", snapshots[0].Data)
	}
}

// TestStripNeverTouchesTheFileSystem verifies that the whole chain reads nothing
// and writes nothing: the path it is given does not exist, and nothing appears
// where it would have been written.
func TestStripNeverTouchesTheFileSystem(t *testing.T) {
	const dir = "/gobigo-fixture-does-not-exist"
	const path = dir + "/demo.go"

	const src = "package demo\n" +
		"\n" +
		"// gobigo Time: Θ(1)\n" +
		"func F() {}\n"

	snapshots := []source.Snapshot{snapshot(path, src)}
	results := annotate.Strip(snapshots, syntax.Discover(snapshots))
	if len(results) != 1 {
		t.Fatalf("Strip returned %d results, want 1", len(results))
	}
	if results[0].Outcome != annotate.OutcomeStripped {
		t.Errorf("Outcome = %v, want OutcomeStripped for an in-memory-only source", results[0].Outcome)
	}

	entries, err := os.ReadDir(dir)
	switch {
	case err == nil:
		t.Errorf("the chain created %s holding %d entries", dir, len(entries))
	case errors.Is(err, fs.ErrNotExist):
		// Nothing was written. This is the expected outcome.
	default:
		t.Errorf("ReadDir: %v", err)
	}
}
