package analysis_test

import (
	"bytes"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// maxFuzzSourceBytes bounds the fuzz corpus so one input cannot dominate a run.
const maxFuzzSourceBytes = 8 * 1024

// Equal exercises a three-statement function with an assignment where a
// palindrome scan would have a loop.
const (
	equalRegressionSource = "package demo\nfunc Equal(s string) bool { i,j:=0,len(s); same:=i==j; return same }\n"
	typedErrorSource      = `package demo

func Total(xs []int) int {
	total := 0
	for _, x := range xs {
		total += x
	}
	return total
}

func Broken() int {
	var n int = "text"
	return n
}
`
	closureSource   = "package demo\nfunc Capture(n int) func() int { return func() int { return n } }\n"
	callbackSource  = "package demo\nfunc Run(fn func(int) int) int { return fn(0) + fn(1) }\n"
	malformedSource = "package demo\nfunc Broken( {"
)

// FuzzAnalyze checks how analysis handles parse errors and whether results
// preserve node identity, discovery order and the distinction between a
// single time bound and separate best and worst cases.
func FuzzAnalyze(f *testing.F) {
	for _, seed := range [][]byte{
		[]byte(palindromeSource),
		[]byte(adjacentSource),
		[]byte(adjacentCached),
		[]byte(selectionSource),
		[]byte(selectionCached),
		[]byte(peakSource),
		[]byte(runeFixture()),
		[]byte(lowerBoundFixture()),
		[]byte(binarySearchFixture()),
		[]byte(membershipSource),
		[]byte(scanFixture()),
		[]byte(equalRegressionSource),
		[]byte(typedErrorSource),
		[]byte(closureSource),
		[]byte(callbackSource),
		[]byte(malformedSource),
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > maxFuzzSourceBytes {
			t.Skipf("source is %d bytes, over the %d byte limit", len(data), maxFuzzSourceBytes)
		}
		original := bytes.Clone(data)
		file := discoverFuzzSource(t, data)
		report, err := analysis.Analyze(file)
		if !bytes.Equal(original, data) {
			t.Errorf("discovery or analysis modified its input %q into %q", original, data)
		}

		if !file.Complete {
			if err == nil {
				t.Errorf("incomplete parse of %q reported no error", data)
			}
			if len(report.Results) != 0 {
				t.Errorf("incomplete parse of %q produced %d results", data, len(report.Results))
			}
			return
		}
		if err != nil {
			t.Fatalf("analysis of %q failed: %v", data, err)
		}
		requireResultsInDiscoveryOrder(t, report, file)

		for i, result := range report.Results {
			if result.Search != nil {
				if result.Cases() == nil {
					t.Errorf("result %d of %q has invalid search cases", i, data)
				}
				if result.Time.Supported() {
					t.Errorf("result %d of %q has both search cases and a single time bound", i, data)
				}
			}
			if !result.Time.Supported() {
				if len(result.Time.Assumptions) != 0 {
					t.Errorf("result %d of %q is unsupported but lists assumptions: %v", i, data, result.Time.Assumptions)
				}
				if result.Time.Evidence != nil {
					t.Errorf("result %d of %q is unsupported but carries evidence: %v", i, data, result.Time.Evidence)
				}
			}
		}
	})
}

// discoverFuzzSource parses one source snapshot and requires it to hold exactly
// the one file handed to it.
func discoverFuzzSource(t *testing.T, data []byte) syntax.File {
	t.Helper()
	files := syntax.Discover([]source.Snapshot{{Path: fixturePath, Data: data}})
	if len(files) != 1 {
		t.Fatalf("discovery of %q reported %d files, want 1", data, len(files))
	}
	return files[0]
}
