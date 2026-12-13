package annotate_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// These tests cover the byte-preservation requirements over the representative
// encodings the specification's round-trip guarantee names: LF, CRLF, a UTF-8 byte
// order mark, Unicode source and annotation text, and a missing final newline.
//
// Each case checks the whole guarantee rather than one property: the refresh
// produces the independently written expected bytes, the refreshed bytes strip back
// to the current clean source exactly, a repeated refresh changes nothing, and the
// input snapshot is never mutated.

// TestRefreshPreservesEncodings runs the summary refresh over one fixture per
// encoding and verifies the bytes independently for each.
func TestRefreshPreservesEncodings(t *testing.T) {
	// Each fixture pairs the clean source with the bytes the summary refresh must
	// produce. Both are written out independently of the pipeline, and the
	// annotated form differs from the clean form only by the generated lines and
	// the separator the end:sep marker declares.
	cases := []struct {
		name      string
		clean     string
		annotated string
		funcName  string
		time      string
	}{
		{
			name:  "LF",
			clean: "package demo\n\n// Demo sums a range.\nfunc Demo(n int) int {\n\ttotal := 0\n\treturn total\n}\n",
			annotated: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: Demo\n" +
				"// gobigo| Time: Θ(n)\n" +
				"// gobigo:end:sep\n" +
				"\n" +
				"// Demo sums a range.\n" +
				"func Demo(n int) int {\n" +
				"\ttotal := 0\n" +
				"\treturn total\n" +
				"}\n",
			funcName: "Demo",
			time:     "Θ(n)",
		},
		{
			name:  "CRLF",
			clean: "package demo\r\n\r\n// Demo sums a range.\r\nfunc Demo(n int) int {\r\n\ttotal := 0\r\n\treturn total\r\n}\r\n",
			annotated: "package demo\r\n" +
				"\r\n" +
				"// gobigo:begin\r\n" +
				"// gobigo| Function: Demo\r\n" +
				"// gobigo| Time: Θ(n)\r\n" +
				"// gobigo:end:sep\r\n" +
				"\r\n" +
				"// Demo sums a range.\r\n" +
				"func Demo(n int) int {\r\n" +
				"\ttotal := 0\r\n" +
				"\treturn total\r\n" +
				"}\r\n",
			funcName: "Demo",
			time:     "Θ(n)",
		},
		{
			name:  "BOM",
			clean: "\xef\xbb\xbfpackage demo\n\n// Demo sums a range.\nfunc Demo(n int) int {\n\ttotal := 0\n\treturn total\n}\n",
			annotated: "\xef\xbb\xbf" +
				"package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: Demo\n" +
				"// gobigo| Time: Θ(n)\n" +
				"// gobigo:end:sep\n" +
				"\n" +
				"// Demo sums a range.\n" +
				"func Demo(n int) int {\n" +
				"\ttotal := 0\n" +
				"\treturn total\n" +
				"}\n",
			funcName: "Demo",
			time:     "Θ(n)",
		},
		{
			name:  "Unicode",
			clean: "package démo\n\n// Démo sums a range: Ω(1) per element.\nfunc Démo(n int) int {\n\ttotal := 0\n\treturn total\n}\n",
			annotated: "package démo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: Démo\n" +
				"// gobigo| Time: Θ(n) · Ω(1)\n" +
				"// gobigo:end:sep\n" +
				"\n" +
				"// Démo sums a range: Ω(1) per element.\n" +
				"func Démo(n int) int {\n" +
				"\ttotal := 0\n" +
				"\treturn total\n" +
				"}\n",
			funcName: "Démo",
			time:     "Θ(n) · Ω(1)",
		},
		{
			name:  "missing-final-newline",
			clean: "package demo\n\n// Demo sums a range.\nfunc Demo(n int) int {\n\ttotal := 0\n\treturn total\n}",
			annotated: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: Demo\n" +
				"// gobigo| Time: Θ(n)\n" +
				"// gobigo:end:sep\n" +
				"\n" +
				"// Demo sums a range.\n" +
				"func Demo(n int) int {\n" +
				"\ttotal := 0\n" +
				"\treturn total\n}",
			funcName: "Demo",
			time:     "Θ(n)",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snap, file := discoverOne(t, tc.clean)
			requireParsed(t, file)
			before := append([]byte(nil), snap.Data...)

			provider := func(clean syntax.File) ([]annotate.Request, error) {
				return []annotate.Request{{
					Target:     funcDeclNamed(t, clean, tc.funcName),
					Annotation: summary(field("Function", tc.funcName), field("Time", tc.time)),
				}}, nil
			}

			result, err := refresh(t, snap, file, provider)
			if err != nil {
				t.Fatalf("Refresh: %v", err)
			}
			requireRefreshed(t, result, tc.annotated)
			requireNoMutation(t, before, snap)

			// The refreshed bytes strip back to the current clean source exactly,
			// which is the round-trip guarantee read against the clean snapshot.
			requireRefreshRestoresClean(t, tc.clean, result.Data)

			// A repeated refresh over the refreshed bytes changes nothing, so the
			// encoding-specific bytes are stable and not merely reproducible once.
			again := source.Snapshot{Path: snap.Path, Data: append([]byte(nil), result.Data...)}
			againFile := syntax.Discover([]source.Snapshot{again})[0]
			repeat, err := refresh(t, again, againFile, provider)
			if err != nil {
				t.Fatalf("Refresh repeat: %v", err)
			}
			requireRefreshUnchanged(t, repeat, tc.annotated)
		})
	}
}

// TestRefreshAnnotatingAlreadyAnnotatedIsIdempotentAcrossEncodings confirms the
// idempotency guarantee over the encoded fixtures as well: refreshing annotated
// source with the same requests is a no-op that preserves every byte.
func TestRefreshAnnotatingAlreadyAnnotatedIsIdempotentAcrossEncodings(t *testing.T) {
	cases := []struct{ name, src, funcName string }{
		{
			name: "CRLF",
			src: "package demo\r\n" +
				"\r\n" +
				"// gobigo:begin\r\n" +
				"// gobigo| Function: Demo\r\n" +
				"// gobigo| Time: Θ(n)\r\n" +
				"// gobigo:end:sep\r\n" +
				"\r\n" +
				"// Demo sums a range.\r\n" +
				"func Demo(n int) int {\r\n" +
				"\ttotal := 0\r\n" +
				"\treturn total\r\n" +
				"}\r\n",
			funcName: "Demo",
		},
		{
			name: "BOM",
			src: "\xef\xbb\xbf" +
				"package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: Demo\n" +
				"// gobigo| Time: Θ(n)\n" +
				"// gobigo:end:sep\n" +
				"\n" +
				"// Demo sums a range.\n" +
				"func Demo(n int) int {\n" +
				"\ttotal := 0\n" +
				"\treturn total\n" +
				"}\n",
			funcName: "Demo",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snap, file := discoverOne(t, tc.src)
			requireParsed(t, file)
			before := append([]byte(nil), snap.Data...)

			provider := func(clean syntax.File) ([]annotate.Request, error) {
				return []annotate.Request{{
					Target:     funcDeclNamed(t, clean, tc.funcName),
					Annotation: summary(field("Function", tc.funcName), field("Time", "Θ(n)")),
				}}, nil
			}

			result, err := refresh(t, snap, file, provider)
			if err != nil {
				t.Fatalf("Refresh: %v", err)
			}
			requireRefreshUnchanged(t, result, tc.src)
			requireNoMutation(t, before, snap)
		})
	}
}

// TestRefreshEmptySetProducesCleanSourceAcrossEncodings confirms the explicitly
// empty annotation set yields clean source for every encoding, restoring the
// original bytes exactly rather than merely equivalent ones.
func TestRefreshEmptySetProducesCleanSourceAcrossEncodings(t *testing.T) {
	cases := []struct{ name, annotated, clean string }{
		{
			name: "CRLF",
			annotated: "package demo\r\n" +
				"\r\n" +
				"// gobigo:begin\r\n" +
				"// gobigo| Function: Demo\r\n" +
				"// gobigo| Time: Θ(n)\r\n" +
				"// gobigo:end:sep\r\n" +
				"\r\n" +
				"// Demo sums a range.\r\n" +
				"func Demo(n int) int {\r\n" +
				"\ttotal := 0\r\n" +
				"\treturn total\r\n" +
				"}\r\n",
			clean: "package demo\r\n\r\n// Demo sums a range.\r\nfunc Demo(n int) int {\r\n\ttotal := 0\r\n\treturn total\r\n}\r\n",
		},
		{
			name: "BOM",
			annotated: "\xef\xbb\xbf" +
				"package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: Demo\n" +
				"// gobigo| Time: Θ(n)\n" +
				"// gobigo:end:sep\n" +
				"\n" +
				"// Demo sums a range.\n" +
				"func Demo(n int) int {\n" +
				"\ttotal := 0\n" +
				"\treturn total\n" +
				"}\n",
			clean: "\xef\xbb\xbfpackage demo\n\n// Demo sums a range.\nfunc Demo(n int) int {\n\ttotal := 0\n\treturn total\n}\n",
		},
		{
			name: "missing-final-newline",
			annotated: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: Demo\n" +
				"// gobigo| Time: Θ(n)\n" +
				"// gobigo:end:sep\n" +
				"\n" +
				"// Demo sums a range.\n" +
				"func Demo(n int) int {\n" +
				"\ttotal := 0\n" +
				"\treturn total\n}",
			clean: "package demo\n\n// Demo sums a range.\nfunc Demo(n int) int {\n\ttotal := 0\n\treturn total\n}",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snap, file := discoverOne(t, tc.annotated)
			requireParsed(t, file)
			before := append([]byte(nil), snap.Data...)

			result, err := refresh(t, snap, file, func(syntax.File) ([]annotate.Request, error) {
				return nil, nil
			})
			if err != nil {
				t.Fatalf("Refresh: %v", err)
			}

			// The empty set produces the clean source exactly: the original bytes
			// are preserved on the input and the clean bytes come back out.
			requireRefreshed(t, result, tc.clean)
			requireNoMutation(t, before, snap)
			if strings.Contains(string(result.Data), "gobigo") {
				t.Error("the empty annotation set left generated content behind")
			}
		})
	}
}
