package preview

import (
	"strings"
	"testing"
)

// The benchmarks cover the shapes the previews actually see: one annotation
// inserted in a large file, scattered edits in a large file, and a file built
// from a handful of repeated lines.

func benchFile(lines int) ([]byte, []byte) {
	alphabet := []string{
		"package demo\n", "\n", "func f() {\n", "\ttotal += v\n", "}\n",
		"\t// gobigo Time: Θ(1)\n", "}",
	}
	lcg := newLCG(7)
	before := generated(lcg, alphabet, lines)
	after := mutate(lcg, before, alphabet)
	return before, after
}

func BenchmarkUnifiedSingleInsertion(b *testing.B) {
	before := []byte(strings.Repeat("}\n", 20000) + "func f() {\n}\n")
	after := []byte(strings.Repeat("}\n", 20000) + "// gobigo: O(1)\nfunc f() {\n}\n")
	b.ReportAllocs()
	for b.Loop() {
		if Unified("demo.go", before, after) == nil {
			b.Fatal("no patch")
		}
	}
}

func BenchmarkUnifiedScatteredEdits(b *testing.B) {
	before, after := benchFile(50000)
	b.ReportAllocs()
	for b.Loop() {
		if Unified("demo.go", before, after) == nil {
			b.Fatal("no patch")
		}
	}
}

func BenchmarkUnifiedRepeatedLines(b *testing.B) {
	before := []byte(strings.Repeat("\t}\n", 50000))
	after := []byte(strings.Repeat("\t}\n", 49999))
	b.ReportAllocs()
	for b.Loop() {
		if Unified("demo.go", before, after) == nil {
			b.Fatal("no patch")
		}
	}
}

func BenchmarkUnifiedIdentical(b *testing.B) {
	before, _ := benchFile(50000)
	b.ReportAllocs()
	for b.Loop() {
		Unified("demo.go", before, before)
	}
}
