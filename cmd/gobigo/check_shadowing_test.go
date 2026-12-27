package main

import (
	"strings"
	"testing"
)

const shadowNames = "package demo\n\ntype int = string\n"
const shadowOps = "package demo\nfunc Join(a, b int) int { return a + b }\n"
const unaffected = "func Safe(int bool) bool { return !int }\n"

func TestCheckSelectedTypeConflict(t *testing.T) {
	root := workspace(t, map[string]string{"names.go": shadowNames, "ops.go": shadowOps + unaffected})
	before := snapshotTree(t, root)
	var first string
	for _, targets := range [][]string{{"ops.go", "names.go"}, {"names.go", "ops.go"}, {"."}, {"./...", "names.go", "."}} {
		stdout, stderr, code := execute(t, append([]string{"check", "--max-time=constant"}, targets...)...)
		if code != checkInconclusive || stderr != "" {
			t.Fatalf("%v: code %d, %s\n%s", targets, code, stderr, stdout)
		}
		if first != "" && first != stdout {
			t.Errorf("order changed output for %v", targets)
		}
		first = stdout
		for _, want := range []string{"ops.go: func Join, line 2: unknown", "predeclared type int", "names.go line 3",
			"ops.go: func Safe, line 3: Θ(1)", "1 within, 0 over, 1 inconclusive", "outcome: inconclusive"} {
			if !strings.Contains(flatten(stdout), want) {
				t.Errorf("%v missing %q:\n%s", targets, want, stdout)
			}
		}
	}
	stdout, stderr, code := execute(t, "check", "--max-time=constant", "ops.go")
	if code != exitSuccess || stderr != "" || !strings.Contains(stdout, "2 within") {
		t.Errorf("unselected sibling affected verdict: %d %s %s", code, stderr, stdout)
	}
	stdout, stderr, code = execute(t, "check", ".")
	if code != checkInconclusive || stderr != "" || !strings.Contains(flatten(stdout), "2 established") {
		t.Errorf("bare inventory changed: %d %s %s", code, stderr, stdout)
	}
	requireTreeUnchanged(t, root, before)
}

func TestCheckTypeConflictScope(t *testing.T) {
	const pre = "package demo\n"
	const partial = `package demo
func Join(a, b int) int {
 //gobigo:skip-check separate work
 x := a
 return x + b
}
`
	const skip = pre + "//gobigo:skip-check intentional work\nfunc Join(a,b int)int{return a+b}\n"
	const alias = pre + "type ID = int\nfunc Join(a,b ID)ID{return a+b}\n"
	const globals = pre + "var a,b int\nfunc Compare()bool{return a<b}\n"
	const linear = "func Sum(n int) int { c := 0; for range n { c++ }; return c }\n"
	for _, tt := range []struct {
		name  string
		files map[string]string
		code  int
		words []string
	}{
		{"Alias", map[string]string{"ops.go": alias, "names.go": shadowNames}, checkInconclusive, []string{"names.go line 3", "1 unknown"}},
		{"Globals", map[string]string{"ops.go": globals, "names.go": shadowNames}, checkInconclusive, []string{"names.go line 3", "1 unknown"}},
		{"Package", map[string]string{"ops.go": shadowOps, "names.go": "package other\ntype int string\n"}, exitSuccess, []string{"1 within"}},
		{"Directory", map[string]string{"ops.go": shadowOps, "sub/names.go": shadowNames}, exitSuccess, []string{"1 within"}},
		{"Local", map[string]string{"ops.go": shadowOps, "names.go": pre + "func Other(){type int=string}\n"},
			exitSuccess, []string{"func Join, line 2: Θ(1)", "func Other, line 2: Θ(1)", "2 within"}},
		{"LocalStringWork", map[string]string{"ops.go": shadowOps, "names.go": pre +
			"func Other(a,b string) string {type int=string;var x int=a;return x+b}\n"},
			checkInconclusive, []string{"func Join, line 2: Θ(1)", "func Other, line 2: unknown", "1 within", "1 inconclusive"}},
		{"Skipped", map[string]string{"ops.go": skip + unaffected, "names.go": shadowNames}, exitSuccess, []string{"intentional work", "1 within"}},
		{"Partial", map[string]string{"ops.go": partial, "names.go": shadowNames}, checkInconclusive, []string{"declaration bound unknown", "separate work", "line 5: unknown", "names.go line 3", "0 within, 0 over, 1 inconclusive"}},
		{"Over", map[string]string{"ops.go": shadowOps, "names.go": shadowNames, "other/loop.go": pre + linear}, checkNeedsImprovement, []string{"1 over", "names.go line 3", "outcome: needs improvement"}},
		{"Failure", map[string]string{"ops.go": shadowOps, "names.go": shadowNames, "bad.go": pre + "func bad("}, exitFailure, []string{"run failed", "names.go line 3"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := workspace(t, tt.files)
			before := snapshotTree(t, root)
			stdout, stderr, code := execute(t, "check", "--max-time=constant", "./...")
			if code != tt.code {
				t.Errorf("exit %d, want %d: %s %s", code, tt.code, stdout, stderr)
			}
			for _, word := range tt.words {
				if !strings.Contains(flatten(stdout), word) {
					t.Errorf("missing %q in %s", word, stdout)
				}
			}
			requireTreeUnchanged(t, root, before)
		})
	}
}

// Two equal-length strings can still cost a linear comparison, so a package-level
// declaration of true or false invalidates a proof built on the constants.
const booleanNames = "package demo\nvar true, false string\nvar A, B = &true, &false\n"
const booleanOps = "package demo\nfunc Equal() bool { return true == false }\n"

func TestCheckBooleanConstantConflict(t *testing.T) {
	root := workspace(t, map[string]string{"names.go": booleanNames, "ops.go": booleanOps + unaffected})
	before := snapshotTree(t, root)
	var first string
	for _, targets := range [][]string{{"names.go", "ops.go"}, {"ops.go", "names.go"}} {
		stdout, stderr, code := execute(t, append([]string{"check", "--max-time=constant"}, targets...)...)
		if code != checkInconclusive || stderr != "" {
			t.Fatalf("%v: code %d, %s\n%s", targets, code, stderr, stdout)
		}
		if first != "" && stdout != first {
			t.Errorf("order changed output for %v", targets)
		}
		first = stdout
		flat := flatten(stdout)
		firstClause, secondClause := strings.Index(flat, "predeclared Boolean constant false"),
			strings.Index(flat, "predeclared Boolean constant true")
		for _, want := range []string{"ops.go: func Equal, line 2: unknown", "is shadowed by names.go line 2",
			"ops.go: func Safe, line 3: Θ(1)", "1 within, 0 over, 1 inconclusive", "outcome: inconclusive",
			"0 with a type-checking gap"} {
			if !strings.Contains(flat, want) {
				t.Errorf("%v missing %q:\n%s", targets, want, stdout)
			}
		}
		if firstClause < 0 || secondClause <= firstClause {
			t.Errorf("%v did not name both constants in order:\n%s", targets, stdout)
		}
	}
	// Only the selected file is checked in isolation, so its own proof stands.
	stdout, stderr, code := execute(t, "check", "--max-time=constant", "ops.go")
	if code != exitSuccess || stderr != "" || !strings.Contains(flatten(stdout), "func Equal, line 2: Θ(1)") {
		t.Errorf("unselected sibling affected verdict: %d %s %s", code, stderr, stdout)
	}
	// A bare inventory keeps the single-file analysis results.
	stdout, _, code = execute(t, "check", ".")
	if code != checkInconclusive || !strings.Contains(flatten(stdout), "func Equal, line 2: Θ(1)") {
		t.Errorf("bare inventory changed: %d %s", code, stdout)
	}
	requireTreeUnchanged(t, root, before)
}

func TestCheckBooleanConstantScope(t *testing.T) {
	const pre = "package demo\n"
	const ops = booleanOps
	const linear = "func Sum(n int) int { c := 0; for range n { c++ }; return c }\n"
	const transitive = "package demo\nvar a, b = true, false\nfunc Chain() bool { return Chain2() }\n" +
		"func Chain2() bool { return a == b }\n"
	const shifted = "package demo\n//line imaginary.go:900\nvar true, false string\n"
	const partial = `package demo
func Equal() bool {
 //gobigo:skip-check separate work
 flag := true
 return flag == false
}
`
	for _, tt := range []struct {
		name  string
		args  []string
		files map[string]string
		code  int
		words []string
	}{
		{"Const", []string{"check", "--max-time=constant", "./..."},
			map[string]string{"ops.go": ops, "names.go": pre + "const true, false = 1, 2\n"},
			checkInconclusive, []string{"func Equal, line 2: unknown", "predeclared Boolean constant false",
				"predeclared Boolean constant true", "names.go line 2"}},
		{"PhysicalLine", []string{"check", "--max-time=constant", "./..."},
			map[string]string{"ops.go": ops, "names.go": shifted},
			checkInconclusive, []string{"func Equal, line 2: unknown", "names.go line 3"}},
		{"Transitive", []string{"check", "--max-time=constant", "./..."},
			map[string]string{"ops.go": transitive, "names.go": booleanNames},
			checkInconclusive, []string{"func Chain, line 3: unknown", "func Chain2, line 4: unknown",
				"is shadowed by names.go line 2", "0 within, 0 over, 2 inconclusive"}},
		{"Partial", []string{"check", "--max-time=constant", "./..."},
			map[string]string{"ops.go": partial, "names.go": booleanNames},
			checkInconclusive, []string{"declaration bound unknown", "separate work", "line 5: unknown",
				"names.go line 2", "0 within, 0 over, 1 inconclusive"}},
		{"Violation", []string{"check", "--max-time=constant", "./..."},
			map[string]string{"ops.go": ops + linear, "names.go": booleanNames},
			checkNeedsImprovement, []string{"func Equal, line 2: unknown", "func Sum, line 3: Θ(1 + N)",
				"1 over", "1 inconclusive", "outcome: needs improvement"}},
		{"Package", []string{"check", "--package", "--max-time=constant", "./..."},
			map[string]string{"ops.go": ops, "names.go": booleanNames},
			checkInconclusive, []string{"func Equal, line 2: unknown", "0 within"}},
		{"Directory", []string{"check", "--max-time=constant", "./..."},
			map[string]string{"ops.go": ops, "sub/names.go": booleanNames},
			exitSuccess, []string{"func Equal, line 2: Θ(1)", "1 within"}},
		{"OtherPackage", []string{"check", "--max-time=constant", "./..."},
			map[string]string{"ops.go": ops, "names.go": "package other\nvar true, false string\n"},
			exitSuccess, []string{"func Equal, line 2: Θ(1)", "1 within"}},
		{"Local", []string{"check", "--max-time=constant", "./..."},
			map[string]string{"ops.go": ops, "names.go": pre + "func Other(n int) int { var true = n; return true }\n"},
			exitSuccess, []string{"func Equal, line 2: Θ(1)", "func Other, line 2: Θ(1)", "2 within"}},
		// The universe's iota is an untyped counter, not a Boolean constant, so a
		// package-level iota cannot invalidate a Boolean proof.
		{"Iota", []string{"check", "--max-time=constant", "./..."},
			map[string]string{"ops.go": ops, "names.go": pre + "const iota = 1\n"},
			exitSuccess, []string{"func Equal, line 2: Θ(1)", "1 within"}},
		{"MethodAndField", []string{"check", "--max-time=constant", "./..."},
			map[string]string{"ops.go": ops,
				"names.go": pre + "type box struct{ true string }\nfunc (b box) Get() string { return b.true }\n" +
					"type other struct{}\nfunc (other) true() string { return \"y\" }\n"},
			exitSuccess, []string{"func Equal, line 2: Θ(1)"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := workspace(t, tt.files)
			before := snapshotTree(t, root)
			stdout, stderr, code := execute(t, tt.args...)
			if code != tt.code {
				t.Errorf("exit %d, want %d: %s %s", code, tt.code, stdout, stderr)
			}
			for _, word := range tt.words {
				if !strings.Contains(flatten(stdout), word) {
					t.Errorf("missing %q in %s", word, stdout)
				}
			}
			requireTreeUnchanged(t, root, before)
		})
	}
}

// A package-level declaration of any predeclared name replaces the universe's
// object for the whole package, so a proof that reads one of them in another file
// cannot be verified in isolation. Every fixture is valid Go on its own and
// together, and the inferred globals are mutable through A and B, so the sibling's
// declaration really does change the type Eq compares.
func TestCheckPredeclaredNameConflict(t *testing.T) {
	const pre = "package demo\n"
	const inferred = "package demo\nvar x, y = int(1), int(2)\nvar A, B = &x, &y\nfunc Eq() bool { return x == y }\n"
	const typeNames = "package demo\nvar int = func(n int64) string { return \"z\" }\n"
	const inferredLen = "package demo\nvar x, y = len(\"a\"), len(\"b\")\nvar A, B = &x, &y\nfunc Eq() bool { return x == y }\n"
	const stringLen = "package demo\nvar len = func(s string) string { return s }\n"
	const inferredCount = "package demo\nconst k = iota\nvar x, y = k, k\nvar A, B = &x, &y\nfunc Eq() bool { return x == y }\n"
	const sized = "package demo\nfunc Sized(s string) int { return len(s) }\n"
	// intLen shadows len without changing what Sized returns, so the direct and
	// transitive controls type-check as a package as well as file by file.
	const intLen = "package demo\nvar len = func(s string) int { return 0 }\n"
	const transitive = "package demo\nvar text = \"ab\"\nfunc Via() int { return Sized() }\nfunc Sized() int { return len(text) }\n"
	const linear = "func Sum(n int) int { c := 0; for range n { c++ }; return c }\n"
	// A generic argument spells the universe's zero value, so a sibling's package-level
	// nil decides the type pick infers and the type Eq then compares. The directive
	// excludes the helper only, and Safe is an unrelated bound the guard must keep.
	const zeroOps = "package demo\n\n//gobigo:skip-check separate helper\nfunc pick[T any](a *T, v T) T {return v}\n\n" +
		"var x, y = pick(nil, 1), pick(nil, 2)\n\nvar A, B = &x, &y\n\nfunc Eq() bool {return x == y}\n\n" +
		"func Safe(flag bool) bool { return !flag }\n"
	const zeroNames = "package demo\n\nvar nil *any\n"
	const zeroLocal = "package demo\nfunc Other() bool { nil := 1; return nil == 1 }\n" +
		"func Picked(nil, other int) bool { return nil == other }\n"
	// A method selected through an instantiated type resolves to an instantiated
	// method object, so the values it returns reach the declaration that spells
	// the shadowed int only when that object is traced back to its origin. A bound
	// method value and a method expression share the cause, and a value from an
	// unrelated declaration keeps its own bound.
	const genericOps = "package demo\ntype Box[T any] struct{}\n\n" +
		"//gobigo:skip-check helper\nfunc (Box[T]) Get() (z int) {return}\n\n" +
		"var x, y = Box[bool]{}.Get(), Box[bool]{}.Get()\nvar A, B = &x, &y\n\n" +
		"func Eq() bool {return x == y}\n\nfunc Safe(flag bool) bool { return !flag }\n"
	const boundOps = "package demo\ntype Box[T any] struct{}\n\n" +
		"//gobigo:skip-check helper\nfunc (Box[T]) Get() (z int) {return}\n\n" +
		"var holder Box[bool]\nvar get = holder.Get\n\n" +
		"var x, y = get(), get()\nvar A, B = &x, &y\n\n" +
		"func Eq() bool {return x == y}\n"
	const expressionOps = "package demo\ntype Box[T any] struct{}\n\n" +
		"//gobigo:skip-check helper\nfunc (Box[T]) Get() (z int) {return}\n\n" +
		"var get = Box[bool].Get\nvar holder Box[bool]\n\n" +
		"var x, y = get(holder), get(holder)\nvar A, B = &x, &y\n\n" +
		"func Eq() bool {return x == y}\n"
	const unrelatedOps = "package demo\ntype Box[T any] struct{}\n\n" +
		"//gobigo:skip-check helper\nfunc (Box[T]) Get() (z int) {return}\n\n" +
		"type Count int32\nfunc Read() Count { return 7 }\n\n" +
		"var x, y = Read(), Read()\nvar A, B = &x, &y\n\n" +
		"func Eq() bool {return x == y}\n"
	for _, tt := range []struct {
		name  string
		args  []string
		files map[string]string
		code  int
		words []string
	}{
		{"InferredType", []string{"check", "--max-time=constant", "./..."},
			map[string]string{"ops.go": inferred, "names.go": typeNames},
			checkInconclusive, []string{"func Eq, line 4: unknown", "predeclared type int",
				"names.go line 2", "0 within, 0 over, 1 inconclusive"}},
		{"InferredBuiltin", []string{"check", "--max-time=constant", "./..."},
			map[string]string{"ops.go": inferredLen, "names.go": stringLen},
			checkInconclusive, []string{"func Eq, line 4: unknown", "predeclared function len",
				"names.go line 2", "0 within, 0 over, 1 inconclusive"}},
		{"InferredConstant", []string{"check", "--max-time=constant", "./..."},
			map[string]string{"a.go": inferredCount, "b.go": pre + "const iota = \"abc\"\n"},
			checkInconclusive, []string{"func Eq, line 5: unknown", "predeclared constant iota",
				"b.go line 2", "0 within, 0 over, 1 inconclusive"}},
		{"DeclaredFunction", []string{"check", "--max-time=constant", "./..."},
			map[string]string{"ops.go": sized, "names.go": pre + "func len(s string) int { return 0 }\n"},
			checkInconclusive, []string{"func Sized, line 2: unknown", "predeclared function len",
				"names.go line 2"}},
		{"ZeroValue", []string{"check", "--max-time=constant", "./..."},
			map[string]string{"ops.go": zeroOps, "names.go": zeroNames},
			checkInconclusive, []string{"func Eq, line 10: unknown", "predeclared zero value nil",
				"names.go line 3", "excluded by directive", "func Safe, line 12: Θ(1)",
				"1 within, 0 over, 1 inconclusive"}},
		{"ZeroValueViolation", []string{"check", "--max-time=constant", "./..."},
			map[string]string{"ops.go": zeroOps + linear, "names.go": zeroNames},
			checkNeedsImprovement, []string{"func Eq, line 10: unknown", "func Sum, line 13: Θ(1 + N)",
				"1 over", "1 inconclusive", "outcome: needs improvement"}},
		{"ZeroValueUnselected", []string{"check", "--max-time=constant", "ops.go"},
			map[string]string{"ops.go": zeroOps, "names.go": zeroNames},
			exitSuccess, []string{"func Eq, line 10: Θ(1)", "2 within"}},
		{"ZeroValueLocal", []string{"check", "--max-time=constant", "./..."},
			map[string]string{"ops.go": zeroOps, "names.go": zeroLocal},
			exitSuccess, []string{"func Eq, line 10: Θ(1)", "4 within"}},
		{"GenericMethod", []string{"check", "--max-time=constant", "./..."},
			map[string]string{"ops.go": genericOps, "names.go": shadowNames},
			checkInconclusive, []string{"func Eq, line 10: unknown", "predeclared type int",
				"names.go line 3", "excluded by directive", "func Safe, line 12: Θ(1)",
				"1 within, 0 over, 1 inconclusive"}},
		{"GenericMethodUnselected", []string{"check", "--max-time=constant", "ops.go"},
			map[string]string{"ops.go": genericOps, "names.go": shadowNames},
			exitSuccess, []string{"func Eq, line 10: Θ(1)", "2 within"}},
		{"GenericMethodPackage", []string{"check", "--package", "--max-time=constant", "./..."},
			map[string]string{"ops.go": genericOps, "names.go": shadowNames},
			checkInconclusive, []string{"func Eq, line 10: unknown", "func Safe, line 12: Θ(1)",
				"1 within, 0 over, 1 inconclusive"}},
		{"BoundMethodValue", []string{"check", "--max-time=constant", "./..."},
			map[string]string{"ops.go": boundOps, "names.go": shadowNames},
			checkInconclusive, []string{"func Eq, line 13: unknown", "predeclared type int",
				"names.go line 3", "0 within, 0 over, 1 inconclusive"}},
		{"MethodExpression", []string{"check", "--max-time=constant", "./..."},
			map[string]string{"ops.go": expressionOps, "names.go": shadowNames},
			checkInconclusive, []string{"func Eq, line 13: unknown", "predeclared type int",
				"names.go line 3", "0 within, 0 over, 1 inconclusive"}},
		{"UnrelatedMethod", []string{"check", "--max-time=constant", "./..."},
			map[string]string{"ops.go": unrelatedOps, "names.go": shadowNames},
			exitSuccess, []string{"func Eq, line 13: Θ(1)", "2 within"}},
		{"Transitive", []string{"check", "--max-time=constant", "./..."},
			map[string]string{"ops.go": transitive, "names.go": intLen},
			checkInconclusive, []string{"func Via, line 3: unknown", "func Sized, line 4: unknown",
				"is shadowed by names.go line 2", "0 within, 0 over, 2 inconclusive"}},
		{"Violation", []string{"check", "--max-time=constant", "./..."},
			map[string]string{"ops.go": sized + linear, "names.go": intLen},
			checkNeedsImprovement, []string{"func Sized, line 2: unknown", "func Sum, line 3: Θ(1 + N)",
				"1 over", "1 inconclusive", "outcome: needs improvement"}},
		{"Unselected", []string{"check", "--max-time=constant", "ops.go"},
			map[string]string{"ops.go": inferred, "names.go": typeNames},
			exitSuccess, []string{"func Eq, line 4: Θ(1)", "1 within"}},
		// A bare inventory keeps the single-file results, established or not.
		{"Bare", []string{"check", "."},
			map[string]string{"ops.go": inferred, "names.go": typeNames},
			checkInconclusive, []string{"func Eq, line 4: Θ(1)", "1 established"}},
		{"Local", []string{"check", "--max-time=constant", "./..."},
			map[string]string{"ops.go": inferred, "names.go": pre + "func Other() { var int = 1; _ = int }\n"},
			exitSuccess, []string{"func Eq, line 4: Θ(1)", "func Other, line 2: Θ(1)", "2 within"}},
		{"OtherPackage", []string{"check", "--max-time=constant", "./..."},
			map[string]string{"ops.go": inferred, "names.go": "package other\nvar int = 1\n"},
			exitSuccess, []string{"func Eq, line 4: Θ(1)", "1 within"}},
		{"Unrelated", []string{"check", "--max-time=constant", "./..."},
			map[string]string{"ops.go": inferred, "names.go": pre + "var intt = 1\nfunc Number() int { return intt }\n"},
			exitSuccess, []string{"func Eq, line 4: Θ(1)", "2 within"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := workspace(t, tt.files)
			before := snapshotTree(t, root)
			stdout, stderr, code := execute(t, tt.args...)
			if code != tt.code {
				t.Errorf("exit %d, want %d: %s %s", code, tt.code, stdout, stderr)
			}
			for _, word := range tt.words {
				if !strings.Contains(flatten(stdout), word) {
					t.Errorf("missing %q in %s", word, stdout)
				}
			}
			requireTreeUnchanged(t, root, before)
		})
	}
}

func TestCheckShadowOrder(t *testing.T) {
	root := workspace(t, map[string]string{
		"a.go":   "package demo\ntype string = []byte\n",
		"b.go":   "package demo\ntype int = uint64\n",
		"ops.go": "package demo\nfunc Both(n int,xs []string) bool { return n > 0 }\n",
	})
	before := snapshotTree(t, root)
	var previous string
	for _, targets := range [][]string{{"a.go", "b.go", "ops.go"}, {"ops.go", "b.go", "a.go"}} {
		stdout, _, code := execute(t, append([]string{"check", "--max-time=constant"}, targets...)...)
		flat := flatten(stdout)
		first, second := strings.Index(flat, "b.go line 2"), strings.Index(flat, "a.go line 2")
		if code != checkInconclusive || first < 0 || second <= first || (previous != "" && stdout != previous) {
			t.Fatalf("unexpected type order or outcome: %d %s", code, stdout)
		}
		previous = stdout
	}
	requireTreeUnchanged(t, root, before)
}
