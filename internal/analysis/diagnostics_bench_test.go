package analysis_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// Reuse a parsed file so the benchmark includes type checking and analysis,
// with discovery and formatting outside the timed section.
func BenchmarkAnalyzeDiagnostics(b *testing.B) {
	for _, tc := range []struct {
		name   string
		stride int
	}{
		{"clean", 0},
		{"sparse", 100},
		{"dense", 2},
	} {
		b.Run(tc.name, func(b *testing.B) {
			const count = 2000
			var src strings.Builder
			src.WriteString("package demo\n")
			want := 0
			for i := range count {
				operand := "1"
				if tc.stride != 0 && i%tc.stride == 0 {
					operand = "missing"
					want++
				}
				fmt.Fprintf(&src, "func F%d(x int) int { return x + %s }\n", i, operand)
			}
			files := syntax.Discover([]source.Snapshot{{Path: fixturePath, Data: []byte(src.String())}})
			if len(files) != 1 || !files[0].Complete {
				b.Fatal("incomplete diagnostic fixture")
			}
			b.ReportAllocs()
			for b.Loop() {
				report, err := analysis.Analyze(files[0])
				if err != nil || len(report.TypeErrors) != want {
					b.Fatalf("analyze returned %v with %d diagnostics, want %d", err, len(report.TypeErrors), want)
				}
			}
		})
	}
}
