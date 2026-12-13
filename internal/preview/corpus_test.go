package preview

// corpus holds the byte pairs the annotation workflow actually previews: an
// inserted annotation block with its separator, a removed block, a stale
// annotation rewritten, a duplicate removed, and the byte-level shapes the
// preservation guarantees cover. Exact output is pinned in preview_test.go; what
// these cases establish is that every patch applies forwards to the target and
// backwards to the source.

type corpusCase struct {
	name          string
	before, after []byte
}

func corpus() []corpusCase {
	clean := []byte(
		"package demo\n" +
			"\n" +
			"// Sum adds every element of values and returns the total.\n" +
			"func Sum(values []int) int {\n" +
			"\ttotal := 0\n" +
			"\tfor _, v := range values {\n" +
			"\t\ttotal += v\n" +
			"\t}\n" +
			"\treturn total\n" +
			"}\n")

	annotated := []byte(
		"package demo\n" +
			"\n" +
			"// gobigo:begin\n" +
			"// gobigo| Function: Sum\n" +
			"// gobigo| Input size: n = len(values)\n" +
			"// gobigo| Time (worst): Θ(n)\n" +
			"// gobigo| Iterations: n (total)\n" +
			"// gobigo| Additional space: Θ(1)\n" +
			"// gobigo| Reason: the range loop body runs exactly n times.\n" +
			"// gobigo:end:sep\n" +
			"\n" +
			"// Sum adds every element of values and returns the total.\n" +
			"func Sum(values []int) int {\n" +
			"\t// gobigo Time: Θ(1) | Additional space: Θ(1)\n" +
			"\ttotal := 0\n" +
			"\t// gobigo Time: Θ(n) | Iterations: n (total)\n" +
			"\tfor _, v := range values {\n" +
			"\t\ttotal += v\n" +
			"\t}\n" +
			"\treturn total\n" +
			"}\n")

	stale := []byte(
		"package demo\n" +
			"\n" +
			"// gobigo| Time (worst): Θ(n²)\n" +
			"// gobigo| Reason: an earlier version copied the slice first.\n" +
			"func Sum(values []int) int {\n" +
			"\treturn len(values)\n" +
			"}\n")

	fresh := []byte(
		"package demo\n" +
			"\n" +
			"// gobigo| Time (worst): Θ(n)\n" +
			"// gobigo| Reason: the range loop body runs exactly n times.\n" +
			"func Sum(values []int) int {\n" +
			"\treturn len(values)\n" +
			"}\n")

	duplicated := []byte(
		"package demo\n" +
			"\n" +
			"// gobigo| Time: Θ(1)\n" +
			"// gobigo| Time: Θ(1)\n" +
			"func f() {}\n")
	deduplicated := []byte(
		"package demo\n" +
			"\n" +
			"// gobigo| Time: Θ(1)\n" +
			"func f() {}\n")

	// A plain end block owns no separator, so stripping it leaves the developer's
	// blank line behind.
	plainBlock := []byte(
		"package demo\n" +
			"\n" +
			"// gobigo:begin\n" +
			"// gobigo| Time: Θ(1)\n" +
			"// gobigo:end\n" +
			"\n" +
			"func f() {}\n")
	plainStripped := []byte(
		"package demo\n" +
			"\n" +
			"\n" +
			"func f() {}\n")

	crlf := []byte("\xef\xbb\xbfpackage demo\r\n\r\n// gobigo| Time: Θ(1)\r\nfunc f() {\r\n}\r\n")
	crlfPlain := []byte("\xef\xbb\xbfpackage demo\r\n\r\nfunc f() {\r\n}\r\n")

	mixed := []byte("package demo\n\r\nfunc f() {\r\n}\n")
	mixedAnnotated := []byte("package demo\n\r\n// gobigo: O(1)\r\nfunc f() {\r\n}\n")

	unterminated := []byte("package demo\n\nfunc f() {\n}")
	unterminatedAnnotated := []byte("package demo\n\n// gobigo: O(1)\nfunc f() {\n}")

	repeated := joinBytes(repeatLines("}\n", 5000), []byte("func f() {\n}\n"))
	repeatedMoved := joinBytes(repeatLines("}\n", 5000), []byte("func f() {\n\treturn nil\n}\n"))

	return []corpusCase{
		{"identical", clean, append([]byte(nil), clean...)},
		{"annotate inserts a block", clean, annotated},
		{"strip removes a block", annotated, clean},
		{"stale annotation rewritten", stale, fresh},
		{"duplicate annotation removed", duplicated, deduplicated},
		{"separator removed with its block", annotated, clean},
		{"plain block leaves its blank line", plainBlock, plainStripped},
		{"crlf and byte-order mark", crlfPlain, crlf},
		{"mixed line endings", mixed, mixedAnnotated},
		{"missing final newline", unterminated, unterminatedAnnotated},
		{"empty to content", nil, clean},
		{"content to empty", clean, nil},
		{"single unterminated line", []byte("x"), []byte("y")},
		{"repeated lines, far change", repeated, repeatedMoved},
		{"whole file replaced", clean, []byte("package other\n\nfunc g() {}\n")},
		{"unicode names and payloads", []byte("package démo\n\nfunc Σ(xs []int) int {\n\treturn len(xs)\n}\n"),
			[]byte("package démo\n\n// gobigo: Θ(1) — 常数时间\nfunc Σ(xs []int) int {\n\treturn len(xs)\n}\n")},
	}
}
