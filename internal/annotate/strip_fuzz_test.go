package annotate_test

import (
	"bytes"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// FuzzStrip reconstructs the result from the original bytes and reported ranges.
func FuzzStrip(f *testing.F) {
	for _, seed := range []string{
		"package demo\n\n// gobigo Time: Θ(1)\nfunc F() {}\n",
		"package demo\n\n// gobigo:begin\n// gobigo| Function: F\n// gobigo| Time: Θ(n)\n" +
			"// gobigo+ over every element\n// gobigo:end:sep\n\nfunc F(n int) int { return n }\n",
		"package demo\n\n//go:generate stringer -type T\n//nolint:all\ntype T int\n\n" +
			"// F adds one.\nfunc F() int { return 1 }\n",
		"package demo\n\n// gobigo| Time: Θ(1)\n\nfunc F() {}\n",
		"package demo\n\n// gobigo:begin\n// gobigo| Time: Θ(1)\n\nfunc F() {}\n",
		"package demo\n\n// gobigo\n// gobigo Time:\n\nfunc F() {}\n",
		"\ufeffpackage demo\r\n\r\n// gobigo Time: Θ(1)\r\nfunc F() {\n" +
			"\t// gobigo Time: Θ(1)\n\tx := 1\r\n\t_ = x\n}\n",
		"package demo\n\nfunc F() {",
	} {
		f.Add([]byte(seed))
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 8<<10 {
			return
		}
		snapshots := []source.Snapshot{{Path: syntheticPath, Data: data}}
		before := bytes.Clone(data)
		results := annotate.Strip(snapshots, syntax.Discover(snapshots))
		if len(results) != 1 {
			t.Fatalf("Strip returned %d results for one snapshot", len(results))
		}
		if !bytes.Equal(before, data) {
			t.Fatal("Strip or Discover modified the input")
		}

		result := results[0]
		switch result.Outcome {
		case annotate.OutcomeSkipped, annotate.OutcomeUnchanged:
			if len(result.Removals) != 0 || !bytes.Equal(result.Data, before) {
				t.Fatalf("%v changed the source or reported removals", result.Outcome)
			}
			return
		case annotate.OutcomeStripped:
			if !result.Ownership.Eligible || len(result.Removals) == 0 || bytes.Equal(result.Data, before) {
				t.Fatal("stripped result needs eligible input and an actual removal")
			}
		default:
			t.Fatalf("unexpected outcome %v", result.Outcome)
		}

		kept := make([]byte, 0, len(data))
		cursor := 0
		for i, removal := range result.Removals {
			if !removal.Valid(len(data)) || removal.Start < cursor {
				t.Fatalf("Removals[%d] = [%d,%d) is not a valid range following the one before it", i, removal.Start, removal.End)
			}
			kept = append(kept, data[cursor:removal.Start]...)
			cursor = removal.End
		}
		kept = append(kept, data[cursor:]...)

		if !bytes.Equal(result.Data, kept) {
			t.Error("Strip changed bytes outside the reported ranges")
		}
	})
}
