package analysis

import (
	"go/ast"
	"go/types"
)

// A direct one-hop method wrapper hands its own receiver to another method of
// the same string-backed type, which the conversion rule already proves.
//
//	type tomlBaseType string
//
//	func (btype tomlBaseType) typeString() string { return string(btype) }
//	func (btype tomlBaseType) String() string { return btype.typeString() }
//
// The callee is never re-proved here and the chain never grows: the conversion
// index holds only declarations the string conversion rule itself proves, and one
// of those bodies is a conversion of its receiver and nothing else. So a wrapper
// of a wrapper, a cycle, a second call, an argument, a pointer or a promoted
// receiver, an interface, an alias on either side, an ambiguous name, a blank
// method name, a method the source declares twice and a method of another type all
// stay out.
//
// One verified conversion terminates the chain. Each invocation copies the
// receiver descriptor into the call and the result descriptor back out, so no
// bound depends on how many bytes the receiver holds and an empty receiver still
// pays the fixed work. The declaration, its sole return and the call each state
// the conversion's own conditional Θ(1) over the same shadowing assumption.
// Nothing here claims a traversal, a storage record or a budget certification,
// and the callee and every unrelated method keep the bound they already carry.
func (a *analyzer) composeMethodWrapper(declaration *ast.FuncDecl) (classification, bool) {
	wrapper, ok := a.methodWrapper(declaration)
	if !ok {
		return classification{}, false
	}
	name := methodName(wrapper.callee)
	// Each target gets its own classification, so no evidence slice, assumption
	// slice or reason is shared between the declaration, the return and the call.
	classify := func(clause, reason string) classification {
		return conditionalConstant(a.methodWrapperEvidence(name, wrapper.receiver, clause),
			[]string{stringConversionShadow}, reason)
	}
	class := classify("the entire body is this one call, so no work in the declaration depends on anything the "+
		"receiver holds beyond its descriptor",
		"each invocation forwards the receiver to one direct conversion method and returns the result it produces")
	// The walk visits the return and the call after the declaration.
	a.statements[wrapper.closing] = classify("the return copies the descriptor the forwarded call produced and "+
		"performs no work of its own", "the return hands back the descriptor the forwarded call produced")
	a.expressions[wrapper.call] = classify("the forwarded call performs exactly one verified conversion of its "+
		"own receiver and no other operation the rules do not already charge a constant to",
		"the call forwards the receiver to the conversion method and returns nothing else")
	return class, true
}

// A matched wrapper: the callee the checker resolved, the caller's sole return,
// the direct call it holds and the receiver expression that call reads.
type methodWrapper struct {
	callee   *types.Func
	closing  *ast.ReturnStmt
	call     *ast.CallExpr
	receiver ast.Expr
}

// methodWrapper matches one direct one-hop method wrapper: a method whose entire
// body is one return of a direct zero-argument call to a distinct method of the
// same named non-generic defined string value type, which the method index holds
// as one proved conversion of a declaration the source states once. Every other
// shape — a second statement, another result, an argument, an ellipsis, a
// non-selector callee, an interface, a method expression, a promoted or pointer
// selection, a callee the index does not hold, a call of the method itself, a
// blank name, a caller or a callee the source declares twice over, a receiver an
// alias spells and a declaration the checker reported a problem in — is refused.
func (a *analyzer) methodWrapper(declaration *ast.FuncDecl) (methodWrapper, bool) {
	if declaration.Body == nil || len(declaration.Body.List) != 1 {
		return methodWrapper{}, false
	}
	closing, ok := declaration.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return methodWrapper{}, false
	}
	call, ok := closing.Results[0].(*ast.CallExpr)
	if !ok || call.Ellipsis.IsValid() || len(call.Args) != 0 {
		return methodWrapper{}, false
	}
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return methodWrapper{}, false
	}
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok || function == nil || a.declarationHasProblems(declaration) {
		return methodWrapper{}, false
	}
	// The receiver the call reads has to be a type the checker accepted, and a
	// duplicate declaration still leaves go/types holding a usable object for the
	// name, so the recovered type alone cannot show it was sound.
	if len(a.evidence.brokenTypeNames) != 0 && a.usesBrokenTypeName(declaration) {
		return methodWrapper{}, false
	}
	// The caller and the callee share one signature shape, so the signature and
	// receiver checks the conversion rule runs decide the caller's as well: no type
	// parameter, no variadic, one unnamed predeclared string result, a named
	// nonblank receiver and no parameter.
	if !a.stringConversionSignature(declaration, function) {
		return methodWrapper{}, false
	}
	// The receiver has to be spelled as a locally defined string type itself. The
	// checker resolves an alias to the type it aliases, so a receiver the signature
	// reports says nothing about the spelling the source holds, and a wrapper over
	// an alias forwards to a conversion of a type the caller never named.
	if !a.definedStringReceiver(declaration, function) {
		return methodWrapper{}, false
	}
	// A blank method name is no method a source can select: the checker refuses
	// x._ for it, and it accepts several blank declarations of one name without
	// reporting any of them, so the name states no one method to bound.
	if declaration.Name.Name == "_" {
		return methodWrapper{}, false
	}
	receiver := function.Signature().Recv()
	if receiver == nil || receiver.Name() == "" || receiver.Name() == "_" {
		return methodWrapper{}, false
	}
	// The checker reports a redeclared method at its second declaration only, so
	// the first keeps a usable object and clean diagnostics of its own. A name the
	// source declares twice over answers to no one method, so the caller's own slot
	// has to hold exactly this declaration before it forwards a receiver, whichever
	// file holds the other copy.
	if entry, unique := a.indexedMethod(receiver, function.Name()); !unique || entry.function != function {
		return methodWrapper{}, false
	}
	selection := a.evidence.selections[selector]
	if selection == nil || selection.Kind() != types.MethodVal || selection.Indirect() ||
		len(selection.Index()) != 1 {
		return methodWrapper{}, false
	}
	callee, ok := selection.Obj().(*types.Func)
	if !ok || callee == function {
		return methodWrapper{}, false
	}
	other := callee.Signature().Recv()
	if other == nil || !types.Identical(receiver.Type(), other.Type()) {
		return methodWrapper{}, false
	}
	// The callee's own slot has to hold exactly that declaration and prove the one
	// conversion, so a duplicate callee refuses here too, whatever copy the checker
	// resolved the name to and whichever file holds the other.
	target, unique := a.indexedMethod(other, callee.Name())
	if !unique || target.function != callee || !target.conversion {
		return methodWrapper{}, false
	}
	// The call reads this method's own receiver object, so no shadowing local,
	// field, promotion or alias is in play, and the callee is a method of exactly
	// the named type the signature declares.
	if a.objectOf(selector.X) != receiver {
		return methodWrapper{}, false
	}
	return methodWrapper{callee: callee, closing: closing, call: call, receiver: selector.X}, true
}

// The slot one method declaration claims: the named origin its receiver type
// resolves to and the method's own name. Two declarations that claim one slot are
// one method twice over, whatever spelling each receiver holds, so the slot names
// no single method. A value and a pointer receiver of one type claim one slot,
// every instantiation of one generic type claims the slot of that type, and a
// same-named method of another type claims a slot of its own.
type methodSlot struct {
	receiver types.Type
	name     string
}

// What one slot states: the single declaration that claims it, whether that
// declaration is one direct conversion of its own receiver the string conversion
// rule proves, and the whole-declaration bound a direct one-hop method forward
// may mirror for it. The zero value states no method at all, which is what a slot
// two distinct declarations claim holds from then on.
type methodEntry struct {
	function   *types.Func
	conversion bool
	// forward is the callee's own whole-declaration Θ(1) bound when the slot's one
	// declaration is one of the two shapes the forwarding gate admits — a bounded
	// guard whose body performs no call but a resolved built-in, or one return of
	// one direct read of the callee's own receiver field — over a fixed-cost
	// receiver and one cheap scalar or string result. A direct one-hop method
	// forward reads it and mirrors the bound, the certainty and the assumptions it
	// carries, and never re-proves the callee. A nil pointer states no forwardable
	// proof.
	forward *classification
}

// methodSlotOf names the slot one resolved method declaration claims.
func methodSlotOf(receiver *types.Var, function *types.Func) methodSlot {
	return methodSlot{receiver: methodSlotOrigin(receiver.Type()), name: function.Name()}
}

// methodSlotOrigin keys a slot by the named origin one receiver resolves to, past
// an alias and a pointer and through a generic instantiation, so every spelling of
// one type claims that type's slot. A receiver no named origin names keys the type
// itself, so no two types share a slot by accident. This settles identity only:
// the rules that read a slot gate their own eligibility, and none of them admits a
// generic receiver, which the origin never broadens.
func methodSlotOrigin(receiver types.Type) types.Type {
	resolved := types.Unalias(receiver)
	if pointer, ok := resolved.(*types.Pointer); ok {
		resolved = types.Unalias(pointer.Elem())
	}
	if named, ok := resolved.(*types.Named); ok {
		return named.Origin()
	}
	return resolved
}

// indexedMethod reports what the slot one receiver and name claim, and refuses a
// slot the source declares twice over, which holds no method to forward through.
func (a *analyzer) indexedMethod(receiver *types.Var, name string) (methodEntry, bool) {
	entry, claimed := a.methods[methodSlot{receiver: methodSlotOrigin(receiver.Type()), name: name}]
	return entry, claimed && entry.function != nil
}

// contestedMethodSlot reports whether one method declaration shares its slot with
// another distinct declaration, and words the shared refusal. The slot index is
// settled before any proof runs, so the pair holds in both scopes and the verdict
// never depends on which file the checker reached first — a redeclared method is
// reported at its second declaration only. A blank name states no method a call
// selects, and a declaration the index does not hold claims no slot, so neither is
// contested. The refusal gates the whole declaration, its time and its storage
// record alike.
func (a *analyzer) contestedMethodSlot(declaration *ast.FuncDecl) (string, bool) {
	if declaration.Recv == nil || declaration.Name.Name == "_" {
		return "", false
	}
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok || function == nil {
		return "", false
	}
	receiver := function.Signature().Recv()
	if receiver == nil {
		return "", false
	}
	if entry, claimed := a.methods[methodSlotOf(receiver, function)]; !claimed || entry.function == function {
		return "", false
	}
	return declaration.Name.Name + " is declared over this receiver's type more than once, so it answers to " +
		"no one method and its cost is not established", true
}

// indexMethods records the method declarations of this file in the one slot index
// the whole selection shares, so a wrapper reads its caller and its callee through
// the same collection and never depends on declaration or file order. It runs once
// every file is prepared and the broken-name index has closed over it. Only a
// method enters: the wrapper rule reads methods of the caller's own receiver type,
// and a free function the same shape proves names no receiver to forward.
//
// A slot a second, distinct declaration claims goes to the zero value for good, so
// neither a duplicate wrapper nor a duplicate callee qualifies whichever copy the
// checker resolves and whatever order the files came in. The receiver spelling and
// the composer's own verdict gate conversion eligibility exactly as they gate a
// caller, so a conversion an alias declares over the type it aliases, or one the
// checker reached a diagnostic through, is no callee either. The callee's own
// classification is the composer's and stays untouched.
//
// The classifications the composer records for a proved callee are the ones the
// walk would record for that declaration later, and nothing reads them before
// then, so recording them here changes no result.
func (a *analyzer) indexMethods(parsed *ast.File) {
	for _, declaration := range parsed.Decls {
		funcDecl, ok := declaration.(*ast.FuncDecl)
		if !ok || funcDecl.Recv == nil {
			continue
		}
		function, ok := a.evidence.defs[funcDecl.Name].(*types.Func)
		if !ok || function == nil {
			continue
		}
		receiver := function.Signature().Recv()
		if receiver == nil {
			continue
		}
		slot := methodSlotOf(receiver, function)
		// The checker reports a redeclared method at its second declaration only, so
		// the first keeps a usable object and clean diagnostics of its own and no
		// per-declaration read sees the pair.
		// A slot the source declares twice over stays at the zero value for good, so
		// a third claimant cannot restore a method the pair already spoiled.
		if previous, claimed := a.methods[slot]; claimed && previous.function != function {
			a.methods[slot] = methodEntry{}
			continue
		}
		entry := methodEntry{function: function}
		// A callee the checker reached a diagnostic through proves nothing a wrapper
		// may forward to, and the declared receiver spelling gates the index exactly
		// as it gates a caller, so a conversion an alias declares over the type it
		// aliases is no callee either.
		accepted := len(a.evidence.brokenTypeNames) == 0 || !a.usesBrokenTypeName(funcDecl)
		if accepted && a.definedStringReceiver(funcDecl, function) {
			if _, proved := a.composeStringConversion(funcDecl); proved {
				entry.conversion = true
			}
		}
		// The forward proof settles on the declaring file's own analyzer here too,
		// after the broken-name index has closed and the scalar leaves are indexed,
		// so a caller in any file reads one resolution of the callee whatever the
		// order, and the classification a forward mirrors is the one the rules
		// already prove for the declaration.
		if accepted {
			entry.forward = a.forwardedCallee(funcDecl, function)
		}
		a.methods[slot] = entry
	}
}

// methodWrapperEvidence names what one wrapper target's bound rests on: the
// shape, the checker's own resolution, the receiver the call reads, the one
// conversion the callee performs, and the descriptor the receiver carries, which
// is what makes the bound hold for every receiver length the empty one included.
// The closing clause words what this particular target does. It builds a fresh
// slice per call, so the declaration, its return and the call never share one.
func (a *analyzer) methodWrapperEvidence(callee string, receiver ast.Expr, clause string) []string {
	resolved := "a method object the package declares as "
	if !a.packageMode {
		resolved = "the method object this file declares as "
	}
	return []string{
		"the entire body is one return and performs no other work",
		"the checker resolved the callee to " + resolved + callee + " through the selector's own method selection",
		"the receiver " + describe(receiver) + " is this method's own receiver by the checker's own object, so no " +
			"shadowing local, field, promotion, pointer indirection, alias, ambiguous name or interface dispatch " +
			"is involved",
		"that declaration is one direct conversion of its own receiver, so one invocation performs exactly one " +
			"verified conversion and traverses no byte of the receiver",
		"the receiver is one fixed-size string descriptor, so handing it over by value and handing the result " +
			"back each copy one fixed-size descriptor and cost the same for an empty receiver as for any other",
		clause,
	}
}
