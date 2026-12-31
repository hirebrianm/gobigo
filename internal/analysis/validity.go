package analysis

import (
	"go/ast"
	"go/types"
)

// The shared semantic validity premise one declaration proof reads. Two facts
// decide whether the rest of a declaration's proof means anything, and every path
// that proves a declaration, and every helper index that publishes evidence for
// one, reads them here: the checker reported a problem inside the declaration
// itself, or the declaration reads a name, a count or a storage the broken-name
// closure reached, whether it spells the rejected name itself or takes its width
// or value through one. An object the checker recovered out of a subtree that does
// not check proves nothing.
//
// The premise states validity only. It says nothing about the shape a rule
// recognizes, which a declaration can fail on its own, or about the identity of a
// method name, which the slot index refuses before any rule reads the declaration.
// A refusal stays scoped to the declarations that read the faulty object, so no
// healthy peer loses a bound.
func (a *analyzer) semanticValidity(declaration *ast.FuncDecl) (string, bool) {
	reason := a.declarationValidity(declaration).reason
	return reason, reason == ""
}

// validityFact is what one declaration's premise walk settled: the refusal the
// shared premise states, empty when the declaration passes it, and whether the
// declaration reads a type name the broken-name index reaches at all. The
// construction rules read the second fact, because a positional literal copies the
// whole struct beside it and one faulty field is a fault that literal carries, so
// they refuse the name the premise alone would let stand.
type validityFact struct {
	reason string
	spells bool
}

func (a *analyzer) declarationValidity(declaration *ast.FuncDecl) validityFact {
	if declaration == nil {
		return validityFact{}
	}
	if fact, settled := a.validity[declaration]; settled {
		return fact
	}
	fact := validityFact{}
	if a.declarationHasProblems(declaration) {
		fact.reason = "the type checker reported a problem inside this declaration, so its cost is not classified"
	} else {
		fact = a.dependencyFaults(declaration)
	}
	// Only a package whose broken indexes hold something can answer the premise
	// with a syntax walk, so the map is spent only where a second rule could
	// otherwise repeat it. A clean package leaves it unallocated.
	if a.brokenIndexesHoldAnything() {
		if a.validity == nil {
			a.validity = map[*ast.FuncDecl]validityFact{}
		}
		a.validity[declaration] = fact
	}
	return fact
}

// usesBrokenTypeName reports whether the declaration reads a type name the
// broken-name index reaches, receiver, parameter, result and body included, a
// struct whose only fault is a field name the source declares twice over included.
// The checker's own resolution keys the index, so a rejected name reads as the
// same object whatever role the declaration gives it.
func (a *analyzer) usesBrokenTypeName(declaration *ast.FuncDecl) bool {
	return a.declarationValidity(declaration).spells
}

func (a *analyzer) brokenIndexesHoldAnything() bool {
	return len(a.evidence.brokenTypeNames) != 0 || len(a.evidence.brokenConstants) != 0 ||
		len(a.evidence.brokenVariables) != 0
}

// dependencyFaults walks one declaration's own syntax and settles what it reads
// that the closed indexes refuse, by the object the checker's own resolution keys:
// a type name the broken-name index reaches, a constant the broken-constant index
// reaches, or a storage the broken-variable index reaches — a variable declared
// twice, one derived from a rejected declaration, or one whose own type is a name
// the premise refuses, since the recovered type alone does not show the source
// declared the storage soundly.
//
// A struct name whose only fault is a field name the source declares twice over
// sets spells and states no refusal: the field object carries that fault, so a
// declaration reading only a sound field keeps its bound while the read, store or
// copy of the faulty field refuses on its own.
func (a *analyzer) dependencyFaults(declaration *ast.FuncDecl) validityFact {
	if !a.brokenIndexesHoldAnything() {
		return validityFact{}
	}
	var fact validityFact
	// The walk stops once both facts are settled. Either one alone can still be
	// answered by a read further in, so a stated refusal without a rejected name in
	// hand keeps the walk going.
	settled := func() bool { return fact.reason != "" && fact.spells }
	ast.Inspect(declaration, func(node ast.Node) bool {
		ident, ok := node.(*ast.Ident)
		if !ok || settled() {
			return !settled()
		}
		switch object := a.evidence.uses[ident].(type) {
		case *types.TypeName:
			if !a.evidence.brokenTypeNames[object] {
				return true
			}
			fact.spells = true
			if !a.evidence.localizedFieldFaults[object] {
				fact.reason = declaration.Name.Name + " rests on a name the type checker rejected, or on a name " +
					"that rests on one it rejected, so no cost is established for the declaration"
			}
		case *types.Const:
			if a.evidence.brokenConstants[object] {
				fact.reason = declaration.Name.Name + " reads a count the type checker rejected, or one that " +
					"rests on a rejected declaration, so no cost is established for the declaration"
			}
		case *types.Var:
			if a.evidence.brokenVariables[object] || a.typeRestsOnRejectedName(object.Type()) {
				fact.reason = declaration.Name.Name + " reads storage the type checker rejected, or one that " +
					"rests on a rejected declaration, so no cost is established for the declaration"
			}
		}
		return !settled()
	})
	return fact
}

// typeRestsOnRejectedName reports whether one checked type is an alias or a named
// type whose own name the premise refuses. It states the premise's half of
// typeRestsOnBrokenName: a name the checker rejected still leaves go/types holding
// a usable type for it, and the narrowed index is what shows the name is one a
// declaration may rest on. The name is read before unaliasing, for the reason
// wordTypeIsBroken states.
func (a *analyzer) typeRestsOnRejectedName(typ types.Type) bool {
	switch named := typ.(type) {
	case *types.Alias:
		return a.evidence.brokenTypeNames[named.Obj()] && !a.evidence.localizedFieldFaults[named.Obj()]
	case *types.Named:
		return a.evidence.brokenTypeNames[named.Obj()] && !a.evidence.localizedFieldFaults[named.Obj()]
	default:
		return false
	}
}
