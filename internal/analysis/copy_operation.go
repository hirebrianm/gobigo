package analysis

import (
	"go/ast"
	"go/types"
	"slices"
	"strings"
)

// copyOperands is the pair of slice values one call to the predeclared copy
// names, each resolved to the storage it reads by the checker's own object and
// never by the spelling the source gives it.
//
// One resolution serves every reader of the operation: the copy explanation
// reads the roots and the direct field paths beside them. Whether an operand is
// sound storage is the rule's own premise, and nothing here decides it.
type copyOperands struct {
	destination, source copyReference
}

// copyReference is one operand of a built-in copy: the variable its path roots
// in and the direct field objects it selects on the way to the value,
// outermost first, so a reader can name the path in the order the source writes
// it.
type copyReference struct {
	root   *types.Var
	fields []*types.Var
}

// names reports whether two operands name one and the same slice value: the
// same variable at the root and the same field objects all the way down. The
// fields are compared beside the root and never alone, because two operands can
// select the very same field of two different values. Operands that name
// different values may still name overlapping storage, so this states identity
// and says nothing about disjointness, about a fresh allocation or about any
// physical write.
func (reference copyReference) names(other copyReference) bool {
	return reference.root == other.root && slices.Equal(reference.fields, other.fields)
}

// copyInvocation reports whether one expression is a call to the predeclared
// copy in the two-argument form with no ellipsis, matched by the checker's own
// object.
//
// The invocation guard is the one fact both readers of the operation share: the
// storage rules ask for one bare object on each side of the call, and the copy
// explanation reads the roots and the direct field paths beside them.
func (a *analyzer) copyInvocation(expr ast.Expr) (*ast.CallExpr, bool) {
	call, ok := expr.(*ast.CallExpr)
	if !ok || !a.builtinCall(call, "copy") || call.Ellipsis.IsValid() || len(call.Args) != 2 {
		return nil, false
	}
	return call, true
}

// copyOperandsOf resolves one expression as the two-argument call to the
// predeclared copy and reports the pair of values its operands name.
//
// Each operand has to be a rooted reference, which refuses a computed or opaque
// operand, and every selection on the way has to be one direct field, which
// refuses the indirect and promoted paths the checker still resolves to a field
// object. Parentheses are transparent, as they are for every other rooted
// reference.
func (a *analyzer) copyOperandsOf(expr ast.Expr) (copyOperands, bool) {
	call, ok := a.copyInvocation(expr)
	if !ok {
		return copyOperands{}, false
	}
	destination, ok := a.operandReference(call.Args[0])
	if !ok {
		return copyOperands{}, false
	}
	source, ok := a.operandReference(call.Args[1])
	if !ok {
		return copyOperands{}, false
	}
	return copyOperands{destination: destination, source: source}, true
}

// operandReference resolves one operand expression to the storage it names, in one
// walk from the whole operand down to its root: the variable the path roots in and
// the direct field objects it selects on the way, outermost first.
//
// The walk refuses a selection that is not one direct field reached without an
// indirection: the checker holds a field object for a promoted or an indirect
// selection too, and that object alone does not show the operand reads one field
// of the value the source names. A promoted selection traverses an embedded field
// and so carries more than one index, and a pointer-rooted path is an indirection;
// both are refused here. The method receiver rule and the copy and materialization
// rules read this one walk, so they share one answer to what a rooted reference
// names.
func (a *analyzer) operandReference(expr ast.Expr) (copyReference, bool) {
	var fields []*types.Var
	for {
		switch node := ast.Unparen(expr).(type) {
		case *ast.SelectorExpr:
			selection := a.evidence.selections[node]
			if selection == nil || selection.Kind() != types.FieldVal ||
				len(selection.Index()) != 1 || selection.Indirect() {
				return copyReference{}, false
			}
			field, ok := selection.Obj().(*types.Var)
			if !ok || field == nil || !field.IsField() {
				return copyReference{}, false
			}
			fields = append(fields, field)
			expr = node.X
		case *ast.Ident:
			root := a.objectOf(node)
			if root == nil {
				return copyReference{}, false
			}
			// The walk descends from the whole operand to its root, so the fields
			// arrive innermost first and are turned around once here, leaving the
			// one order every reader of a reference sees.
			slices.Reverse(fields)
			return copyReference{root: root, fields: fields}, true
		default:
			return copyReference{}, false
		}
	}
}

// copyBuiltinPremise is the one condition the copy explanation rests on, stated
// the way the condition reads: the explanation assumes the built-in rather than
// asserting what no single file can show about its siblings.
const copyBuiltinPremise = "assuming copy is the predeclared built-in, it writes into storage that already " +
	"exists and logically copies "

// copyResult closes one explanation by stating the copy's own result count and
// keeping it apart from whatever the enclosing declaration hands back.
const copyResult = ", and returns that count as the copy's own result, which is not a claim about what the " +
	"enclosing declaration hands back"

// classifyCopyCall explains one call to the predeclared copy over two rooted
// slice values, and reports false for every call it does not explain.
//
// What it states is a relationship, not a cost: the operation writes into
// storage that already exists and logically copies the shorter of the two
// lengths, counted where the operation stands. No time and no space follows
// from it, so the classification stays unknown, the copy's own integer result
// stays a value no enclosing rule composes, and nothing is claimed about what
// the caller of the enclosing declaration hands back.
func (a *analyzer) classifyCopyCall(call *ast.CallExpr) (classification, bool) {
	operands, ok := a.copyOperandsOf(call)
	if !ok || !a.copyOperandsSound(call, operands) {
		return classification{}, false
	}
	return unknown(a.copyExplanation(call, operands)), true
}

// copyOperandsSound reports whether the rules may state a fact about this call
// and its two operands.
//
// Two gates stand, each answering a question the shape of the operands cannot.
// The declaration holding the call has to be one whose own shapes settle,
// because a recovered operand can rest on a name or a count the checker
// rejected. And each operand has to be existing storage of a shape the
// operation reads.
func (a *analyzer) copyOperandsSound(call *ast.CallExpr, operands copyOperands) bool {
	if !a.copyCallSettled(call) {
		return false
	}
	return a.copyOperandSound(call.Args[0], operands.destination, false) &&
		a.copyOperandSound(call.Args[1], operands.source, true)
}

// copyCallSettled reports whether the declaration holding the call states
// shapes this analysis can settle.
//
// The call has to sit in a plain function declaration. The analyzer refuses
// every generic declaration outright, so a copy inside one stands in a
// declaration whose own record states nothing at all, and a receiver that states
// a type parameter makes its method generic exactly as `func (b Box[T])` is even
// when the signature itself lists none. A copy in a closure is refused
// conservatively here: the closure is its own record and this rule does not
// settle one. And the declaration has to pass the shared semantic premise: a
// duplicate type declaration, a missing name before the copy or an element the
// checker could not settle all leave the checker holding a usable type that
// proves nothing.
func (a *analyzer) copyCallSettled(call *ast.CallExpr) bool {
	discovered := a.nodes[call]
	if discovered == nil || discovered.Func == nil {
		return false
	}
	enclosing, ok := discovered.Func.Node.(*ast.FuncDecl)
	if !ok || enclosing.Type.TypeParams != nil || a.isGenericReceiver(enclosing.Recv) {
		return false
	}
	_, valid := a.semanticValidity(enclosing)
	return valid
}

// copyOperandSound reports whether one operand is existing storage of a shape
// the predeclared copy reads: a slice, or a string where the operation copies
// from one. A recovered type is evidence like any other and shows neither half
// on its own, so the checked shape, the value record and the broken-name and
// broken-variable indexes are all consulted, by the checker's own object. No
// name the checker rejected may stand under the operand or beneath any field of
// its path, and the element of a slice operand owes the broken-name index the
// same walk every other component reads, because a recovered slice can hide a
// rejected element.
func (a *analyzer) copyOperandSound(argument ast.Expr, reference copyReference, source bool) bool {
	if !a.evidence.valueEstablished(argument) {
		return false
	}
	checked := a.evidence.typeOf(argument)
	if a.evidence.brokenVariables[reference.root] || a.typeRestsOnBrokenName(checked) {
		return false
	}
	for _, field := range reference.fields {
		if a.evidence.brokenVariables[field] {
			return false
		}
	}
	switch stored := underlyingOf(checked).(type) {
	case *types.Slice:
		walk := &descriptorWalk{seen: map[types.Type]struct{}{}, broken: a.evidence.brokenTypeNames}
		return walk.valid(stored.Elem())
	case *types.Basic:
		return source && stored == types.Typ[types.String]
	default:
		return false
	}
}

// copyExplanation states what one explained copy does to storage and the one
// premise it rests on, in the unit the destination's own element type fixes.
func (a *analyzer) copyExplanation(call *ast.CallExpr, operands copyOperands) string {
	unit := copyUnit(a.evidence.typeOf(call.Args[0]))
	if operands.destination.names(operands.source) {
		return copyBuiltinPremise + "len(" + copyOperandName(operands.destination) + ") " + unit +
			", its own length as it stands at this operation, which stays zero for an empty slice and states " +
			"nothing about how much data actually moves" + copyResult
	}
	return copyBuiltinPremise + "min(len(" + copyOperandName(operands.destination) + "), len(" +
		copyOperandName(operands.source) + ")) " + unit + ", the shorter of the two lengths as they stand at " +
		"this operation" + copyResult
}

// copyUnit names what one element of the destination holds, so a reason counts
// the copy in the unit the source's own type fixes rather than one the rule
// invents. A destination of bytes holds bytes and every other element is one
// element. The element is compared as a type and never by the spelling the
// source gives it, so an alias of byte counts as bytes and a defined type over
// it does not.
func copyUnit(destination types.Type) string {
	if slice, ok := underlyingOf(destination).(*types.Slice); ok &&
		types.Identical(slice.Elem(), types.Typ[types.Byte]) {
		return "bytes"
	}
	return "elements"
}

// copyOperandName renders one operand the way a reader would name it, from the
// checker's own objects: the variable at the root and each field the path
// selects through it. It words the explanation and is never an identity test,
// which operandReference settles by object.
func copyOperandName(reference copyReference) string {
	var out strings.Builder
	out.WriteString(reference.root.Name())
	for _, field := range reference.fields {
		out.WriteString(".")
		out.WriteString(field.Name())
	}
	return out.String()
}
