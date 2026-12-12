package annotate_test

import (
	"go/ast"
	"strconv"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// These benchmarks are the performance-regression instrument for annotation
// planning and in-memory insertion. They measure workloads whose statement count
// grows geometrically, so a planner that degrades quadratically shows up as a
// growth rate rather than as a machine-specific threshold. No benchmark asserts
// a wall-clock budget: run them with -benchmem to read ns/op, B/op, and
// allocs/op, and compare runs on one machine and toolchain.
//
// Source discovery happens once, before the measured region, so a benchmark
// reports planning or insertion rather than parsing. Every iteration verifies the
// number of annotations it produced: a plan that silently skipped requests would
// look faster, and must never pass for a result.

// benchStatementCounts are the workload sizes. The smallest is a realistic file;
// the largest is far enough past it to separate linear from quadratic growth.
var benchStatementCounts = []int{100, 500, 1000, 4000}

// benchSource returns a gofmt-clean file whose function body holds exactly n
// standalone statement lines: one target per line, no two targets sharing a
// physical line, and no trailing comment to disturb alignment.
func benchSource(n int) string {
	var b strings.Builder
	b.WriteString("package p\n\nfunc F() {\n")
	for i := 0; i < n; i++ {
		b.WriteString("\t_ = ")
		b.WriteString(strconv.Itoa(i))
		b.WriteByte('\n')
	}
	b.WriteString("}\n")
	return b.String()
}

// benchWorkload discovers one workload and resolves an annotation request for
// every statement of its function body. Discovery and request construction are
// deliberately outside the measured region.
type benchWorkload struct {
	snapshot source.Snapshot
	file     syntax.File
	requests []annotate.Request
	targets  int
}

// benchPrepare builds one workload of n statements, failing the benchmark when
// the source does not discover completely or does not yield exactly n targets.
func benchPrepare(b *testing.B, n int) benchWorkload {
	b.Helper()
	snapshot := source.Snapshot{Path: syntheticPath, Data: []byte(benchSource(n))}
	files := syntax.Discover([]source.Snapshot{snapshot})
	if len(files) != 1 || !files[0].Complete {
		b.Fatalf("workload of %d statements does not discover completely", n)
	}
	file := files[0]

	targets := 0
	requests := make([]annotate.Request, 0, n)
	for _, node := range file.Nodes {
		if _, ok := node.Node.(*ast.AssignStmt); !ok {
			continue
		}
		targets++
		requests = append(requests, annotate.Request{
			Target:     node,
			Annotation: compact(field("Time", "O(1)")),
		})
	}
	if targets != n {
		b.Fatalf("workload holds %d statement targets, want %d", targets, n)
	}
	return benchWorkload{snapshot: snapshot, file: file, requests: requests, targets: n}
}

// BenchmarkPlanAnnotations measures planning alone: resolving every request
// against the snapshot's bytes and its discovery result, without applying the
// plan.
func BenchmarkPlanAnnotations(b *testing.B) {
	for _, n := range benchStatementCounts {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			w := benchPrepare(b, n)
			b.ResetTimer()
			for range b.N {
				plan, err := annotate.PlanAnnotations(w.snapshot.Data, w.file, w.requests)
				if err != nil {
					b.Fatalf("PlanAnnotations: %v", err)
				}
				if len(plan.Placements) != w.targets || len(plan.Skips) != 0 {
					b.Fatalf("plan holds %d placements and %d skips, want %d and 0",
						len(plan.Placements), len(plan.Skips), w.targets)
				}
			}
		})
	}
}

// BenchmarkInsert measures the complete in-memory transformation: planning,
// applying the plan by one forward copy, and validating the candidate.
func BenchmarkInsert(b *testing.B) {
	for _, n := range benchStatementCounts {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			w := benchPrepare(b, n)
			b.ResetTimer()
			for range b.N {
				result := annotate.Insert(w.snapshot, w.file, w.requests)
				if result.Outcome != annotate.OutcomeInserted {
					b.Fatalf("Outcome = %v, want OutcomeInserted (reason %q)",
						result.Outcome, result.Reason)
				}
				if len(result.Plan.Placements) != w.targets {
					b.Fatalf("plan holds %d placements, want %d",
						len(result.Plan.Placements), w.targets)
				}
			}
			// The annotation count is verified directly against the annotated
			// bytes, outside the measured region: every workload's compact
			// annotation owns exactly one "gobigo" line.
			b.StopTimer()
			result := annotate.Insert(w.snapshot, w.file, w.requests)
			if got := strings.Count(string(result.Data), "// gobigo"); got != w.targets {
				b.Fatalf("annotated bytes hold %d annotation lines, want %d",
					got, w.targets)
			}
		})
	}
}
