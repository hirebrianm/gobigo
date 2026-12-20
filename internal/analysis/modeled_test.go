package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// modeledAssumption is the one precondition a modeled call carries. It is
// restated here rather than shared with the rules, so a change to the wording
// fails a test.
func modeledAssumption(name, result string) string {
	return "the import of math/bits was not loaded, so the model assumes math/bits." + name +
		" has the standard signature of one uint64 argument and one " + result +
		" result and takes Θ(1) under the fixed-width model"
}

// modeled wraps declarations in a package clause holding the one import the model
// covers, so a fixture holds only the shapes the case is about.
func modeled(declarations ...string) string {
	return "package demo\n\nimport \"math/bits\"\n\n" + strings.Join(declarations, "\n\n") + "\n"
}

// TestModeledOperationIsOneConditionalConstant covers the two reference wrappers.
//
// Reasoning: the call, the return that hands its result back and the declaration
// each carry conditional Θ(1) and nothing else. The bound is conditional because
// the import was never loaded, so the assumption names its path, the operation
// and its standard signature. No target carries a storage measure or a trip
// count, and the call carries no type the checker established.
func TestModeledOperationIsOneConditionalConstant(t *testing.T) {
	tests := []struct {
		name   string
		caller string
		src    string
		callee string
		result string
	}{
		{
			name:   "count of set bits returns int",
			caller: "Count",
			src:    modeled("func Count(x uint64) int { return bits.OnesCount64(x) }"),
			callee: "OnesCount64",
			result: "int",
		},
		{
			name:   "reversal returns uint64",
			caller: "Flip",
			src:    modeled("func Flip(x uint64) uint64 { return bits.Reverse64(x) }"),
			callee: "Reverse64",
			result: "uint64",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			checkResults(t, report, tt.src, []want{
				{kind: analysis.TargetStatement, anchor: "import ",
					bound: boundUnknown, reason: "import declaration"},
				{kind: analysis.TargetFunction, name: tt.caller, anchor: "func " + tt.caller,
					bound: conditionalBound, certainty: analysis.CertaintyConditional, assumptions: 1,
					reason: "the body performs only supported constant-time operations"},
				{kind: analysis.TargetStatement, anchor: "return ",
					bound: conditionalBound, certainty: analysis.CertaintyConditional, assumptions: 1,
					reason: "return of supported scalar values"},
				{kind: analysis.TargetExpression, anchor: "bits." + tt.callee,
					bound: conditionalBound, certainty: analysis.CertaintyConditional, assumptions: 1,
					reason: "call of the modeled math/bits." + tt.callee + " operation"},
			})
			if !report.ModeledOperation {
				t.Error("the report does not say a modeled operation was classified")
			}
			for _, target := range []struct {
				kind   analysis.TargetKind
				anchor string
			}{
				{analysis.TargetFunction, "func " + tt.caller},
				{analysis.TargetStatement, "return "},
				{analysis.TargetExpression, "bits." + tt.callee},
			} {
				result := wantResult(t, report, tt.src, target.kind, target.anchor)
				if got := result.Time.Assumptions; len(got) != 1 || got[0] != modeledAssumption(tt.callee, tt.result) {
					t.Errorf("%v at %q carries assumptions %q, want the one modeled assumption",
						target.kind, target.anchor, got)
				}
				if result.Space != nil {
					t.Errorf("%v at %q reports a storage measure the model does not prove", target.kind, target.anchor)
				}
				if result.Trips != nil {
					t.Errorf("%v at %q reports a trip count the model does not prove", target.kind, target.anchor)
				}
			}
			call := wantResult(t, report, tt.src, analysis.TargetExpression, "bits."+tt.callee)
			for _, evidence := range []string{
				"the checker bound the qualifier of this selector to the package this file imports as math/bits",
				"the selection names " + tt.callee,
				"the declaration of " + tt.caller + " is one named uint64 parameter and one unnamed " +
					tt.result + " result",
				"the argument x is the parameter itself by the checker's own object",
			} {
				if !contains(call.Time.Evidence, evidence) {
					t.Errorf("the call's evidence does not state %q: %q", evidence, call.Time.Evidence)
				}
			}
		})
	}
}

// TestModeledImportBindsThroughAnAlias covers the import form an alias takes.
//
// Reasoning: the binding is the checker's *types.PkgName and not the qualifier's
// spelling, so an explicit alias binds exactly as the raw path does.
func TestModeledImportBindsThroughAnAlias(t *testing.T) {
	const src = "package demo\n\nimport b \"math/bits\"\n\nfunc Flip(x uint64) uint64 { return b.Reverse64(x) }\n"
	report, _ := analyzeSource(t, src)
	call := wantResult(t, report, src, analysis.TargetExpression, "b.Reverse64(x)")
	if !call.Time.Supported() {
		t.Errorf("bound = %s, want a supported one\n  reason: %s", describeBound(call), call.Reason)
	}
	if !report.ModeledOperation {
		t.Error("the report does not say a modeled operation was classified")
	}
	if got := call.Time.Assumptions; len(got) != 1 ||
		got[0] != modeledAssumption("Reverse64", "uint64") {
		t.Errorf("assumptions = %q, want the one modeled assumption", got)
	}
}

// TestModeledOperationRefusesShapesOutsideTheModel covers what the model refuses.
//
// Reasoning: each fixture is one shape away from the wrapper the model covers,
// and each refusal names itself rather than falling back to a generic reason. A
// missing import hides a type error, so the signature is checked as both the
// spelled name and the type the checker resolved it to. Every refused call leaves
// the report saying no modeled operation was classified.
func TestModeledOperationRefusesShapesOutsideTheModel(t *testing.T) {
	tests := []struct {
		name   string
		src    string
		anchor string
		reason string
	}{
		{
			name:   "parameter is a narrower integer",
			src:    modeled("func Count(x uint32) int { return bits.OnesCount64(x) }"),
			anchor: "bits.OnesCount64(x)",
			reason: "the declaration of Count is not the modeled signature",
		},
		{
			name:   "result is not the operation's own",
			src:    modeled("func Flip(x uint64) int { return bits.Reverse64(x) }"),
			anchor: "bits.Reverse64(x)",
			reason: "the declaration of Flip is not the modeled signature",
		},
		{
			name:   "result types are swapped between the two operations",
			src:    modeled("func Count(x uint64) uint64 { return bits.OnesCount64(x) }"),
			anchor: "bits.OnesCount64(x)",
			reason: "the declaration of Count is not the modeled signature",
		},
		{
			name:   "single named result",
			src:    modeled("func Count(x uint64) (y int) { return bits.OnesCount64(x) }"),
			anchor: "bits.OnesCount64(x)",
			reason: "the declaration of Count is not the modeled signature",
		},
		{
			name:   "single named result in the reversal",
			src:    modeled("func Flip(x uint64) (y uint64) { return bits.Reverse64(x) }"),
			anchor: "bits.Reverse64(x)",
			reason: "the declaration of Flip is not the modeled signature",
		},
		{
			name:   "grouped named results",
			src:    modeled("func Flip(x uint64) (y uint64, z uint64) { return bits.Reverse64(x) }"),
			anchor: "bits.Reverse64(x)",
			reason: "the declaration of Flip is not the modeled signature",
		},
		{
			name:   "grouped named results in the count",
			src:    modeled("func Count(x uint64) (y int, z int) { return bits.OnesCount64(x) }"),
			anchor: "bits.OnesCount64(x)",
			reason: "the declaration of Count is not the modeled signature",
		},
		{
			name:   "blank result name",
			src:    modeled("func Count(x uint64) (_ int) { return bits.OnesCount64(x) }"),
			anchor: "bits.OnesCount64(x)",
			reason: "the declaration of Count is not the modeled signature",
		},
		{
			name:   "blank result name in the reversal",
			src:    modeled("func Flip(x uint64) (_ uint64) { return bits.Reverse64(x) }"),
			anchor: "bits.Reverse64(x)",
			reason: "the declaration of Flip is not the modeled signature",
		},
		{
			name:   "function name is blank",
			src:    modeled("func _(x uint64) int { return bits.OnesCount64(x) }"),
			anchor: "bits.OnesCount64(x)",
			reason: "the declaration is named _, so it has no callable binding",
		},
		{
			name:   "function name is blank in the reversal",
			src:    modeled("func _(x uint64) uint64 { return bits.Reverse64(x) }"),
			anchor: "bits.Reverse64(x)",
			reason: "the declaration is named _, so it has no callable binding",
		},
		{
			name:   "result is an alias of its own type",
			src:    modeled("type Width = int", "func Count(x uint64) Width { return bits.OnesCount64(x) }"),
			anchor: "bits.OnesCount64(x)",
			reason: "the declaration of Count is not the modeled signature",
		},
		{
			name: "result names a shadowed predeclared identifier",
			src: modeled("type mySmall uint8", "type int = mySmall",
				"func Count(x uint64) int { return bits.OnesCount64(x) }"),
			anchor: "bits.OnesCount64(x)",
			reason: "the declaration of Count is not the modeled signature",
		},
		{
			name:   "second parameter",
			src:    modeled("func Count(x uint64, y uint64) int { return bits.OnesCount64(x) }"),
			anchor: "bits.OnesCount64(x)",
			reason: "the declaration of Count is not the modeled signature",
		},
		{
			name:   "unnamed parameter",
			src:    modeled("func Count(uint64) int { return bits.OnesCount64(0) }"),
			anchor: "bits.OnesCount64(0)",
			reason: "the declaration of Count is not the modeled signature",
		},
		{
			name:   "blank parameter",
			src:    modeled("func Count(_ uint64) int { return bits.OnesCount64(0) }"),
			anchor: "bits.OnesCount64(0)",
			reason: "the declaration of Count is not the modeled signature",
		},
		{
			name:   "parameter is an alias of uint64",
			src:    modeled("type Width = uint64", "func Count(x Width) int { return bits.OnesCount64(x) }"),
			anchor: "bits.OnesCount64(x)",
			reason: "the declaration of Count is not the modeled signature",
		},
		{
			name: "uint64 names a package-level alias",
			src: modeled("type myInt int", "type uint64 = myInt",
				"func Count(x uint64) int { return bits.OnesCount64(x) }"),
			anchor: "bits.OnesCount64(x)",
			reason: "the declaration of Count is not the modeled signature",
		},
		{
			name:   "nonmodeled operation with the same signature",
			src:    modeled("func Swap(x uint64) uint64 { return bits.ReverseBytes64(x) }"),
			anchor: "bits.ReverseBytes64(x)",
			reason: "call through ReverseBytes64 is not resolved to a supported operation",
		},
		{
			name:   "extra argument",
			src:    modeled("func Count(x uint64) int { return bits.OnesCount64(x, x) }"),
			anchor: "bits.OnesCount64(x, x)",
			reason: "wrong number of arguments",
		},
		{
			name:   "statement after direct return",
			src:    modeled("func Count(x uint64) int { return bits.OnesCount64(x); return 1 }"),
			anchor: "bits.OnesCount64(x)",
			reason: "the body of Count is not the one direct return",
		},
		{
			name:   "generic declaration",
			src:    modeled("func Reverse[T any](x uint64) uint64 { return bits.Reverse64(x) }"),
			anchor: "bits.Reverse64(x)",
			reason: "the declaration of Reverse is not the modeled signature",
		},
		{
			name:   "second statement in the body",
			src:    modeled("func Count(x uint64) int { count := bits.OnesCount64(x); return count }"),
			anchor: "bits.OnesCount64(x)",
			reason: "the body of Count is not the one direct return",
		},
		{
			name:   "call inside a larger expression",
			src:    modeled("func Count(x uint64) int { return bits.OnesCount64(x) + 1 }"),
			anchor: "bits.OnesCount64(x)",
			reason: "the body of Count is not the one direct return",
		},
		{
			name:   "chained calls",
			src:    modeled("func Flip(x uint64) uint64 { return bits.Reverse64(bits.Reverse64(x)) }"),
			anchor: "bits.Reverse64(x)",
			reason: "the body of Flip is not the one direct return",
		},
		{
			name:   "chained calls, outermost",
			src:    modeled("func Flip(x uint64) uint64 { return bits.Reverse64(bits.Reverse64(x)) }"),
			anchor: "bits.Reverse64(bits.Reverse64(x))",
			reason: "the argument of the call to math/bits.Reverse64 is not a plain variable reference",
		},
		{
			name: "call inside a function literal",
			src: modeled("func Count(x uint64) int {\n" +
				"\tf := func() int { return bits.OnesCount64(x) }\n" +
				"\treturn f()\n" +
				"}"),
			anchor: "bits.OnesCount64(x)",
			reason: "the modeled call is inside a function literal",
		},
		{
			name:   "unmodeled operation of the same package",
			src:    modeled("func Count(x uint64) int { return bits.Reverse8(x) }"),
			anchor: "bits.Reverse8(x)",
			reason: "call through Reverse8 is not resolved to a supported operation",
		},
		{
			name: "declaration the checker reports a problem in",
			src: modeled("func Count(x uint64) int { return bits.OnesCount64(x) }",
				"var Count = 1"),
			anchor: "bits.OnesCount64(x)",
			reason: "the type checker reported a problem in the declaration of Count",
		},
		{
			name: "qualifier is a local of the same name",
			src: modeled("type counter struct{ width uint64 }",
				"func (c counter) OnesCount64() int { return 0 }",
				"func Count(bits counter) int { return bits.OnesCount64() }"),
			anchor: "bits.OnesCount64()",
			reason: "call through OnesCount64 is not resolved to a supported operation",
		},
		{
			name:   "no argument",
			src:    modeled("func Count(x uint64) int { return bits.OnesCount64() }"),
			anchor: "bits.OnesCount64()",
			reason: "called with the wrong number of arguments",
		},
		{
			name:   "ellipsis argument",
			src:    modeled("func Count(x uint64) int { return bits.OnesCount64(x...) }"),
			anchor: "bits.OnesCount64(x...)",
			reason: "called with an ellipsis",
		},
		{
			name:   "argument is another variable",
			src:    modeled("var y uint64", "func Count(x uint64) int { return bits.OnesCount64(y) }"),
			anchor: "bits.OnesCount64(y)",
			reason: "is not the parameter x of the enclosing declaration",
		},
		{
			name:   "argument is a conversion",
			src:    modeled("func Count(x uint64) int { return bits.OnesCount64(uint64(x)) }"),
			anchor: "bits.OnesCount64(uint64(x))",
			reason: "the argument of the call to math/bits.OnesCount64 is not a plain variable reference",
		},
		{
			name:   "second import in the file",
			src:    "package demo\n\nimport (\n\t\"math/bits\"\n\t\"fmt\"\n)\n\nfunc Count(x uint64) int { return bits.OnesCount64(x) }\n",
			anchor: "bits.OnesCount64(x)",
			reason: "call through OnesCount64 is not resolved to a supported operation",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			call := findResult(t, report, tt.src, analysis.TargetExpression, tt.anchor)
			if call == nil {
				t.Fatalf("the report holds no expression result at %q", tt.anchor)
			}
			wantUnknown(t, *call, tt.reason)
			if report.ModeledOperation {
				t.Error("the report says a modeled operation was classified for a refused call")
			}
			if !hasLimitation(report, "imports were not loaded") {
				t.Errorf("the report does not keep the import visible: %v", report.Limitations)
			}
			if strings.Contains(strings.Join(report.Limitations, "\n"), "modeled operations contribute to conditional bounds") {
				t.Errorf("the limitation claims a modeled exception for a refused call: %v", report.Limitations)
			}
		})
	}
}

// TestModeledImportFormsOutsideTheModel covers the import forms the model refuses.
//
// Reasoning: a blank import declares no qualifier and a dot import puts the members
// in the file's own scope, so neither is the package-qualified call the model
// covers, and a file with a second import has more than one binding for a
// qualifier to resolve against. Each of these reports no modeled operation and
// keeps the import as a limitation with no exception stated.
func TestModeledImportFormsOutsideTheModel(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{
			name: "blank import",
			src:  "package demo\n\nimport _ \"math/bits\"\n\nfunc Count(x uint64) int { return x }\n",
		},
		{
			name: "dot import",
			src:  "package demo\n\nimport . \"math/bits\"\n\nfunc Count(x uint64) int { return OnesCount64(x) }\n",
		},
		{
			name: "a different package",
			src:  "package demo\n\nimport \"strings\"\n\nfunc Count(x string) string { return strings.ToUpper(x) }\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			if report.ModeledOperation {
				t.Error("the report says a modeled operation was classified")
			}
			if !hasLimitation(report, "imports were not loaded") {
				t.Errorf("the report does not keep the import visible: %v", report.Limitations)
			}
			if strings.Contains(strings.Join(report.Limitations, "\n"), "modeled operations contribute to conditional bounds") {
				t.Errorf("the limitation states a modeled exception: %v", report.Limitations)
			}
		})
	}
}

// TestModeledOperationDoesNotPropagateToACaller covers the boundary beside the
// direct scalar-leaf rule.
//
// Reasoning: the modeled bound is conditional, and a leaf's own cost has to be an
// established unconditional constant before a caller may sum it. A call of a
// modeled wrapper therefore stays unknown, which is what keeps the model from
// becoming a propagation path.
func TestModeledOperationDoesNotPropagateToACaller(t *testing.T) {
	src := modeled(
		"func Count(x uint64) int { return bits.OnesCount64(x) }",
		"func Use(x uint64) int { return Count(x) + 1 }",
	)
	report, _ := analyzeSource(t, src)
	call := wantResult(t, report, src, analysis.TargetExpression, "Count(x)")
	wantUnknown(t, call, "its declaration is not a scalar leaf")
	use := wantResult(t, report, src, analysis.TargetFunction, "func Use")
	wantUnknown(t, use, "Count is not a supported operation")
}

// TestModeledLimitationStatesTheException covers how the report describes an
// import a rule does model.
//
// Reasoning: the import stays listed as not loaded, because it is. What changes is
// only the claim about the work that depends on one, which the model narrows for
// the file it applied to.
func TestModeledLimitationStatesTheException(t *testing.T) {
	withModel, _ := analyzeSource(t, modeled("func Count(x uint64) int { return bits.OnesCount64(x) }"))
	withoutModel, _ := analyzeSource(t, "package demo\n\nimport \"math/bits\"\n\nfunc Count(x uint64) int { return x }\n")
	if !withModel.ModeledOperation {
		t.Error("the modeled file does not report a modeled operation")
	}
	if withoutModel.ModeledOperation {
		t.Error("a file with no modeled call reports one")
	}
	modeled := "imports were not loaded: math/bits; modeled operations contribute to conditional bounds and " +
		"all other import-dependent work is unknown"
	if !hasLimitation(withModel, modeled) {
		t.Errorf("the modeled report does not state the modeled case: %v", withModel.Limitations)
	}
	blanket := "imports were not loaded: math/bits; every import is outside this isolated analysis, so the " +
		"operations that depend on one are unknown"
	if !hasLimitation(withoutModel, blanket) {
		t.Errorf("the unmodeled report lost the blanket claim: %v", withoutModel.Limitations)
	}
	if hasLimitation(withModel, blanket) {
		t.Errorf("the modeled report keeps the blanket claim: %v", withModel.Limitations)
	}
}

// contains reports whether a list holds one entry.
func contains(list []string, want string) bool {
	for _, entry := range list {
		if strings.Contains(entry, want) {
			return true
		}
	}
	return false
}
