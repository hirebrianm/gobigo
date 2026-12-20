package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
	"strconv"
	"strings"
)

// composeSwitch has verified the integer tag and ordinary literal returns.
// A modeled fallback can bound the declaration without classifying the
// switch, fallback return or imported call in isolation.

// fmtPath is the one import path the formatted fallback rule models.
const fmtPath = "fmt"

// bindsImportSpec reports whether the file's import specifications bind one
// unambiguous qualifier to path: exactly one specification of the path, in a
// form that binds a qualifier, and no other specification resolving to the same
// local name. A blank import declares no qualifier and a dot import puts the
// members in the file's own scope, so neither binds one.
//
// Import diagnostics are excluded from declaration checks. A conflicting
// qualifier can still resolve to the first import in go/types, so check both
// the number of imports of the path and the uniqueness of the local name. The
// formatted switch fallback and the fixed affix rule each read one binding
// taken this way for their own path.
func bindsImportSpec(parsed *ast.File, path string) bool {
	matches := 0
	qualifier := ""
	for _, spec := range parsed.Imports {
		imported, err := strconv.Unquote(spec.Path.Value)
		if err != nil || imported != path {
			continue
		}
		if spec.Name != nil && (spec.Name.Name == "_" || spec.Name.Name == ".") {
			return false
		}
		matches++
		qualifier = importedQualifier(spec, path)
	}
	if matches != 1 {
		return false
	}
	for _, spec := range parsed.Imports {
		imported, err := strconv.Unquote(spec.Path.Value)
		if err != nil || imported == path {
			continue
		}
		if name := importedQualifier(spec, imported); name != "_" && name == qualifier {
			return false
		}
	}
	return true
}

// importedQualifier returns the qualifier name one import specification binds:
// its explicit name, or the final slash component of its path when the path
// implies the qualifier, which is how the unloaded checker reads it.
func importedQualifier(spec *ast.ImportSpec, path string) string {
	if spec.Name != nil {
		return spec.Name.Name
	}
	return path[strings.LastIndexByte(path, '/')+1:]
}

// Record the import assumption only after the whole fallback matches.
func (a *analyzer) formattedSwitch(caller string, input *types.Var, fallback ast.Stmt) (classification, bool) {
	if caller == "_" {
		// A declaration named _ has no callable binding for the bound to describe.
		return classification{}, false
	}
	call, ok := formattedFallback(fallback)
	if !ok || !formatIsOneVerb(call.Args[0]) || !a.formattedQualifier(call) || !a.formattedArgument(call, input) {
		return classification{}, false
	}
	a.modeledOperation = true
	return conditionalConstant(
		formattedSwitchEvidence(input.Name()),
		[]string{formattedSprintfAssumption, intShadowAssumption},
		formattedSwitchReason(caller, input.Name()),
	), true
}

// The fallback must return one call with a format and one value.
func formattedFallback(fallback ast.Stmt) (*ast.CallExpr, bool) {
	returning, ok := fallback.(*ast.ReturnStmt)
	if !ok || len(returning.Results) != 1 {
		return nil, false
	}
	call, ok := returning.Results[0].(*ast.CallExpr)
	if !ok || call.Ellipsis.IsValid() || len(call.Args) != 2 {
		return nil, false
	}
	return call, true
}

// Check the decoded literal so an escaped percent sign such as \x25 counts.
// Requiring the exact %d sequence excludes widths, flags and precision.
func formatIsOneVerb(argument ast.Expr) bool {
	literal, ok := argument.(*ast.BasicLit)
	if !ok || literal.Kind != token.STRING {
		return false
	}
	value, err := strconv.Unquote(literal.Value)
	if err != nil {
		return false
	}
	return strings.Count(value, "%") == 1 && strings.Contains(value, "%d")
}

// Check object identity so a shadowing variable with a Sprintf method
// cannot stand in for the package.
func (a *analyzer) formattedQualifier(call *ast.CallExpr) bool {
	if !a.bindsFmtImport {
		return false
	}
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "Sprintf" {
		return false
	}
	qualifier, ok := selector.X.(*ast.Ident)
	if !ok {
		return false
	}
	binding, ok := a.evidence.object(qualifier).(*types.PkgName)
	return ok && binding.Imported() != nil && binding.Imported().Path() == fmtPath
}

// Converting the original tag to predeclared int rules out custom formatters.
func (a *analyzer) formattedArgument(call *ast.CallExpr, input *types.Var) bool {
	conversion, ok := call.Args[1].(*ast.CallExpr)
	if !ok || conversion.Ellipsis.IsValid() || len(conversion.Args) != 1 {
		return false
	}
	if !a.isPredeclared(conversion.Fun, types.Typ[types.Int]) {
		return false
	}
	operand, ok := conversion.Args[0].(*ast.Ident)
	return ok && a.evidence.object(operand) == input
}

// Only this particular use of the variadic Sprintf is modeled.
const formattedSprintfAssumption = "fmt was not loaded, so the model assumes standard fmt.Sprintf behavior " +
	"and constant work for this fixed format and one machine integer"

// Another file can shadow the conversion even if this file resolves it.
const intShadowAssumption = "the predeclared int is not shadowed by a declaration this analysis cannot read"

// Evidence covers the comparison count and output length independently.
func formattedSwitchEvidence(input string) []string {
	return []string{
		"the source bounds the number of case tests of the switch on the integer input " + input,
		"every ordinary clause returns one string literal directly",
		"the fallback returns one call of fmt.Sprintf with one source-fixed format literal holding exactly one %d verb",
		"the call writes the format's fixed text plus the decimal digits and at most one minus sign of one machine integer, so the output has a bounded length",
		"the single value argument is the plain predeclared int conversion of " + input + " itself, so the verb reads one fixed-width value and never consults a user-defined Formatter, String or Error method",
		"returning the formatted string copies only its fixed-size descriptor",
	}
}

// formattedSwitchReason states why the whole declaration is constant per invocation.
func formattedSwitchReason(caller, input string) string {
	return caller + " selects a string literal from a fixed list of integer cases, or formats " + input +
		" into one bounded label, and neither path does work proportional to any input"
}
