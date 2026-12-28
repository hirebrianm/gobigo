package analysis

import (
	"go/ast"
	gobconstant "go/constant"
	"go/token"
	"go/types"
)

// guardSlotKind names what one result position accepts on every path.
type guardSlotKind uint8

const (
	slotScalar guardSlotKind = iota
	slotString
	slotSlice
	slotReference
	slotStruct
)

// A validated guard result position. A string, a slice, a reference and a
// struct slot retain the declared type so every path can be checked against
// the exact type after unaliasing.
type guardSlot struct {
	kind guardSlotKind
	typ  types.Type
}

// guardSlots validates the signature the guard rule accepts and reports the
// kind every result position accepts. It collects into the proof the reference
// parameters that still require a direct nil comparison in a validated guard
// condition. The guard's own input restrictions stay here; the result position
// loop is shared with the direct result rule and lives in resultSlots. An
// unsupported signature or position returns nil.
func (a *analyzer) guardSlots(declaration *ast.FuncDecl, proof *guardProof) []guardSlot {
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok {
		return nil
	}
	signature := function.Signature()
	if signature.Variadic() || signature.TypeParams().Len() != 0 {
		return nil
	}
	if !a.guardReceiverEligible(declaration, function) {
		return nil
	}
	if !a.guardParametersEligible(function, proof) {
		return nil
	}
	return a.resultSlots(declaration, function)
}

// resultSlots validates every declared result position and reports the kind
// each one accepts. The guard rule and the direct result rule share this loop;
// their input restrictions stay separate. Check both syntax and type identity
// because a string alias has the same type but a different spelling, and a
// string, slice, reference or struct position keeps the declared type every
// expression must match.
func (a *analyzer) resultSlots(declaration *ast.FuncDecl, function *types.Func) []guardSlot {
	signature := function.Signature()
	results := signature.Results()
	declared := declaration.Type.Results
	if results.Len() == 0 || declared == nil || len(declared.List) != results.Len() {
		return nil
	}
	slots := make([]guardSlot, results.Len())
	for index, field := range declared.List {
		if len(field.Names) != 0 {
			return nil
		}
		result := results.At(index)
		if result.Name() != "" {
			return nil
		}
		// A defined string result keeps its own identity, so both string kinds
		// retain the declared type every expression has to match.
		if a.isPredeclared(field.Type, types.Typ[types.String]) || a.definedString(field.Type, function) != nil {
			slots[index] = guardSlot{kind: slotString, typ: types.Unalias(result.Type())}
			continue
		}
		// The assertion is on the checked type, so a named or aliased slice
		// qualifies and a slice with an invalid component does not.
		if isSliceType(result.Type()) && validDescriptorType(result.Type()) {
			slots[index] = guardSlot{kind: slotSlice, typ: types.Unalias(result.Type())}
			continue
		}
		// A pointer, a map, a channel and an interface are all fixed-size
		// references, so one proof covers every one of them. nilComparable is
		// the test the guard's own parameter rule applies, and the spelling
		// must not reuse a predeclared type name for another type.
		if nilComparable(result.Type()) && a.unshadowedType(field.Type) {
			slots[index] = guardSlot{kind: slotReference, typ: types.Unalias(result.Type())}
			continue
		}
		// A fixed-cost struct result is one local non-generic named struct
		// whose declared fields all have fixed cost. The slot retains the
		// declared type after unaliasing, and the spelling must not reuse a
		// predeclared name for another type.
		if a.unshadowedType(field.Type) {
			if named, isNamed := types.Unalias(result.Type()).(*types.Named); isNamed && a.isLocalNamedStruct(named, function) {
				slots[index] = guardSlot{kind: slotStruct, typ: types.Unalias(result.Type())}
				continue
			}
		}
		if a.resultTypeCause(field.Type) != "" {
			return nil
		}
		if !isFixedWidthScalar(result.Type()) {
			return nil
		}
		slots[index] = guardSlot{kind: slotScalar}
	}
	return slots
}

// What one declaration's accepted paths proved: the assumptions they left,
// deduplicated, the reference parameters that still await a nil test, and
// which results cost more than a plain descriptor copy. A refused path leaves
// its half-recorded state behind, but the whole declaration is refused along
// with it.
type guardProof struct {
	assumptions []string
	indexed     bool
	views       bool
	sliceViews  bool
	// structParams records that at least one parameter is a fixed-cost struct
	// value, so the proof states what passing one costs.
	structParams bool
	// indexedElement records that one indexed read supplied an element that is
	// not a string, so the shared clause names the element copy rather than the
	// string read alone.
	indexedElement bool
	// required holds the reference parameters that still await one direct nil
	// comparison in a validated guard condition, matched by checker identity.
	// It stays nil for a signature without such a parameter.
	required map[*types.Var]bool
	// narrowed records that one returned channel legally narrowed its direction
	// from the type of the returned value to the declared result type. The proof
	// names the narrowing once, however many results or arms supplied one.
	narrowed bool
	// literalJoins is the guard rule's own admission, set once when the proof is
	// created: only the guard rule accepts a compile-time concatenation of
	// string literals in a returned expression, because its proof accounts for
	// every path of the branch. The direct result rule shares these result
	// checks and keeps the narrower shapes it states for itself.
	literalJoins bool
	// foldedJoins records that one proved return concatenated string literals
	// the checker settles into a single constant string.
	foldedJoins bool
}

// accept takes one expression that is a constant per evaluation, carrying the
// preconditions it depends on into the declaration proof.
func (p *guardProof) accept(part classification) bool {
	if !constantPerEvaluation(part) {
		return false
	}
	p.assume(part.assumptions...)
	return true
}

func (p *guardProof) assume(more ...string) {
	p.assumptions = appendAssumptions(p.assumptions, more...)
}

// indexedReadClause names the extra cost of a string result that reads one
// slice element. It claims no safety for the index.
const indexedReadClause = "each indexed string result includes the cost of computing " +
	"its index and a bounds check"

// indexedElementReadClause names the extra cost of a result that reads one
// element which is not a string. It claims no safety for the index.
const indexedElementReadClause = "each indexed result includes the cost of computing " +
	"its index, a bounds check and copying one fixed-size element"

// Describe the work of forming a view without promising bounds safety.
const substringViewClause = "each substring result does constant work per explicit bound and copies " +
	"one fixed-size descriptor sharing the bytes of an existing string"

// Describe the work of forming a slice view without promising bounds safety
// or anything about what retains the shared storage afterwards.
const sliceViewClause = "each slice view result does constant work per explicit bound and copies " +
	"one fixed-size descriptor sharing the backing data of an existing slice"

// structParamClause states what passing one fixed-cost struct value parameter
// costs: the copy covers a source-fixed number of declared fields, and the
// proof follows none of the data those fields refer to. An empty struct copies
// its fixed-size value alone, and the clause stays accurate for that shape as
// well. Nothing here claims storage, retention or safety.
const structParamClause = "each fixed-cost struct parameter copies one fixed-size value covering a " +
	"source-fixed number of declared fields, and the copy traverses none of the data those fields refer to"

// literalJoinClause states what one returned concatenation of string literals
// costs. Every leaf of the tree is a literal, so the expression is a constant
// the compiler settles before the call runs and the checker records one
// constant string value for: the return copies that single fixed-size descriptor
// and no join executes per call. The clause claims nothing about the contents
// the joined literals name.
const literalJoinClause = "one returned expression joins string literals into a compile-time constant, " +
	"so the return copies one fixed-size descriptor and performs no join per call"

// classify states the declaration's bound: the explanation of its shape, the
// cost of the views and indexed reads it proved, in that order, and the
// assumptions the returns left.
func (p guardProof) classify(name string, guards int, declared bool, slots []guardSlot) classification {
	evidence, reason := guardExplanation(name, guards, declared, slots)
	return p.conclude(evidence, reason)
}

// conclude finishes one proof: the clauses for the struct parameters, the
// indexed reads and the views the proof recorded, in that order, then the bound
// qualified by the assumptions the returns left. The guard proof and the
// direct result proof end here, so the shared clauses and the assumption
// handling are stated once. The struct parameter clause appears once, however
// many such parameters the signature holds, and a proof without them keeps the
// clauses it always had. The indexed clause names the element copy whenever one
// indexed read supplied an element that is not a string, so a mixed list stays
// accurate; a proof of string reads alone keeps the clause it always had.
func (p guardProof) conclude(evidence []string, reason string) classification {
	if p.structParams {
		evidence = append(evidence, structParamClause)
	}
	if p.foldedJoins {
		evidence = append(evidence, literalJoinClause)
	}
	if p.indexed {
		if p.indexedElement {
			evidence = append(evidence, indexedElementReadClause)
		} else {
			evidence = append(evidence, indexedReadClause)
		}
	}
	if p.views {
		evidence = append(evidence, substringViewClause)
	}
	if p.sliceViews {
		evidence = append(evidence, sliceViewClause)
	}
	if p.narrowed {
		evidence = append(evidence, channelNarrowClause)
	}
	if len(p.assumptions) > 0 {
		return conditionalConstant(evidence, p.assumptions, reason)
	}
	return constant(evidence, reason)
}

// guardReturnResults checks one return against every result position; both the
// guard rule and the direct result rule run it. Require one expression per
// result, even when a single call could supply a tuple. The guard rule records
// its proof on the declaration alone, while the direct rule records the same
// proof on the declaration and its sole return.
func (a *analyzer) guardReturnResults(proof *guardProof, slots []guardSlot, statement *ast.ReturnStmt) bool {
	if len(statement.Results) != len(slots) {
		return false
	}
	for position, slot := range slots {
		if !a.guardSlotResult(proof, slot, statement.Results[position]) {
			return false
		}
	}
	return true
}

// guardSlotResult checks one returned expression against one result slot. A
// subscript read of a non-scalar slot takes the shared element proof first, so
// an element that is itself a slice or a fixed-cost struct reads like the other
// element kinds. Each slot checks its other expressions separately.
func (a *analyzer) guardSlotResult(proof *guardProof, slot guardSlot, returned ast.Expr) bool {
	if node, isIndex := ast.Unparen(returned).(*ast.IndexExpr); isIndex && slot.kind != slotScalar {
		return a.guardIndexedResult(proof, slot, node)
	}
	if slot.kind == slotStruct {
		return a.guardStructResult(slot, returned)
	}
	switch slot.kind {
	case slotString:
		return a.guardStringResult(proof, slot, returned)
	case slotSlice:
		return a.guardSliceResult(proof, slot, returned)
	case slotReference:
		return a.guardReferenceResult(proof, slot, returned)
	default:
		return proof.accept(a.classifyExpr(returned))
	}
}

// unshadowedType reports whether one declared type expression spells a predeclared
// name only where the checker resolved that name to the universe object.
//
// A local type declaration reusing a predeclared name denotes a different type,
// and the spelling would then name one thing while denoting another. Genuine uses
// of error, any and the other predeclared names pass, because the checker resolves
// them to the universe objects of those names. Only identifiers denoting type
// names take part, so a struct field or an interface parameter that happens to
// carry a predeclared name does not shadow anything.
func (a *analyzer) unshadowedType(declared ast.Expr) bool {
	shadowed := false
	ast.Inspect(declared, func(node ast.Node) bool {
		ident, ok := node.(*ast.Ident)
		if !ok {
			return true
		}
		typeName, isType := a.evidence.object(ident).(*types.TypeName)
		reserved := types.Universe.Lookup(ident.Name)
		if !isType || reserved == nil || typeName == reserved {
			return true
		}
		shadowed = true
		return false
	})
	return !shadowed
}

// guardReferenceResult checks one reference expression: the predeclared nil, a
// variable or a field that already holds the exact declared type, or a
// bidirectional channel that legally narrows to the declared one-directional
// type. Nothing here forms, converts or reaches a new value, so the return
// copies one descriptor.
func (a *analyzer) guardReferenceResult(proof *guardProof, slot guardSlot, returned ast.Expr) bool {
	node := ast.Unparen(returned)
	if a.isNilLiteral(node) {
		proof.assume(nilShadowAssumption)
		return true
	}
	if a.rootedVariable(node) == nil {
		return false
	}
	if a.matchesSlotType(slot, node) {
		return true
	}
	if a.evidence.resolved(node) && channelNarrowing(types.Unalias(a.evidence.typeOf(node)), slot.typ) {
		proof.narrowed = true
		return true
	}
	return false
}

// guardStructResult checks one struct expression: an empty literal, which
// zero-initializes one value in place, or a variable or a verified chain of
// checker-resolved fields rooted in one that already holds the exact declared
// type. Either way the copy covers a source-fixed number of declared fields
// and traverses none of the data those fields refer to. A subscript read never
// reaches here; guardSlotResult gives it the shared element proof. A selector
// outside such a chain, a nonempty literal, a call, a dereference and a
// conversion do not supply a struct result here.
func (a *analyzer) guardStructResult(slot guardSlot, returned ast.Expr) bool {
	node := ast.Unparen(returned)
	if literal, isLiteral := node.(*ast.CompositeLit); isLiteral {
		return len(literal.Elts) == 0 && a.matchesSlotType(slot, node)
	}
	return a.rootedVariable(node) != nil && a.matchesSlotType(slot, node)
}

// guardSliceResult checks one slice expression against its declared type and
// records the assumptions of nil or explicit bounds.
func (a *analyzer) guardSliceResult(proof *guardProof, slot guardSlot, returned ast.Expr) bool {
	node := ast.Unparen(returned)
	if a.isNilLiteral(node) {
		proof.assume(nilShadowAssumption)
		return true
	}
	if !a.matchesSlotType(slot, node) {
		return false
	}
	if slice, isView := node.(*ast.SliceExpr); isView {
		layers, proved := a.sliceViewLayers(slice)
		if !proved {
			return false
		}
		proof.assume(layers...)
		proof.sliceViews = true
		return true
	}
	return a.rootedVariable(node) != nil
}

// guardStringResult checks one string expression: a substring view, a
// compile-time concatenation of string literals on the guard's own path, or
// something that supplies a descriptor of the declared type directly. An
// element read never reaches here; guardSlotResult gives it the shared
// element proof.
func (a *analyzer) guardStringResult(proof *guardProof, slot guardSlot, returned ast.Expr) bool {
	switch node := ast.Unparen(returned).(type) {
	case *ast.SliceExpr:
		if !a.matchesSlotType(slot, node) {
			return false
		}
		layers, proved := a.sliceViewLayers(node)
		if !proved {
			return false
		}
		proof.assume(layers...)
		proof.views = true
		return true
	default:
		if proof.literalJoins && a.guardLiteralJoin(proof, node) {
			return true
		}
		return a.stringReturnQualifies(slot, node)
	}
}

// guardLiteralJoin admits one returned expression the compiler settles before
// the call runs: a + tree whose every leaf is a string literal, with
// parentheses transparent at any depth. Such an expression is a constant
// string and the checker records one constant string value for it, so the
// return copies one fixed-size descriptor exactly as a single literal does.
//
// Nothing else joins. A variable, a field or a call may leave work the source
// does not fix, and the guard rule refuses them as it always has. A named
// constant or an explicit conversion of literals can fold into one constant
// too, but the deliberately narrow syntax of literal leaves excludes them.
func (a *analyzer) guardLiteralJoin(proof *guardProof, expr ast.Expr) bool {
	if _, isJoin := ast.Unparen(expr).(*ast.BinaryExpr); !isJoin {
		return false
	}
	if !a.evidence.resolved(expr) {
		return false
	}
	value := a.evidence.types[expr].Value
	if value == nil || value.Kind() != gobconstant.String {
		return false
	}
	if !literalJoinTree(expr) {
		return false
	}
	proof.foldedJoins = true
	return true
}

// literalJoinTree walks one + tree and reports whether every leaf is a string
// literal. Parentheses are transparent, and any other operator or operand
// shape refuses the whole tree.
func literalJoinTree(expr ast.Expr) bool {
	switch node := ast.Unparen(expr).(type) {
	case *ast.BasicLit:
		return node.Kind == token.STRING
	case *ast.BinaryExpr:
		return node.Op == token.ADD && literalJoinTree(node.X) && literalJoinTree(node.Y)
	default:
		return false
	}
}

// A constant, variable or field can supply a string descriptor directly. A
// variable or a field must carry the exact declared result type; a well-typed
// constant needs no identity check, because the declaration would not compile
// without one.
func (a *analyzer) stringReturnQualifies(slot guardSlot, node ast.Expr) bool {
	if a.fixedStringOperand(node) {
		return true
	}
	return a.rootedVariable(node) != nil && a.matchesSlotType(slot, node)
}

// matchesSlotType reports whether one expression carries the declared type of
// its result slot. A defined string or a named slice result keeps its own
// identity, so a variable, a field or a view of another type does not supply it.
func (a *analyzer) matchesSlotType(slot guardSlot, node ast.Expr) bool {
	return a.evidence.resolved(node) &&
		types.Identical(types.Unalias(a.evidence.typeOf(node)), slot.typ)
}

// definedString reports the locally defined string type one declared type
// expression spells, or nil when it spells none.
//
// The spelling must be a plain identifier that is not a predeclared name, and
// the checker's own object must denote a non-generic named type of the
// declaration's package whose underlying type is the built-in string. The
// IsAlias test refuses an alias whatever representation go/types uses for it;
// a type parameter, an instantiated generic type, a qualified name and a
// composite spelling are refused as well.
func (a *analyzer) definedString(expr ast.Expr, owner *types.Func) types.Type {
	ident, ok := expr.(*ast.Ident)
	if !ok || types.Universe.Lookup(ident.Name) != nil {
		return nil
	}
	typeName, ok := a.evidence.object(ident).(*types.TypeName)
	if !ok || typeName.IsAlias() {
		return nil
	}
	named, ok := typeName.Type().(*types.Named)
	if !ok || named.Obj() == nil || named.Obj().Pkg() != owner.Pkg() ||
		named.TypeParams().Len() != 0 || named.TypeArgs().Len() != 0 {
		return nil
	}
	if underlyingOf(named) != types.Typ[types.String] {
		return nil
	}
	return named
}

// guardIndexedResult checks one subscript against a string, a slice, a
// reference or a fixed-cost struct slot: one element of a slice, reached
// through a plain variable or a verified field path, with a checked integer
// index. The slice element and the subscript must agree on one type after
// unaliasing. That type must
// match the slot exactly or legally narrow a channel direction to it, so a
// conversion, a boxing and a mismatched element do not qualify. Nothing here
// says the index is in bounds; the proof charges the cost of the index and
// requires one bounds check.
func (a *analyzer) guardIndexedResult(proof *guardProof, slot guardSlot, index *ast.IndexExpr) bool {
	if !a.evidence.resolved(index) || !a.evidence.resolved(index.X) {
		return false
	}
	slice, ok := underlyingOf(a.evidence.typeOf(index.X)).(*types.Slice)
	if !ok || a.rootedVariable(index.X) == nil {
		return false
	}
	element := types.Unalias(slice.Elem())
	if !types.Identical(types.Unalias(a.evidence.typeOf(index)), element) {
		return false
	}
	if !types.Identical(element, slot.typ) {
		// The element may still supply the result when it legally narrows a
		// channel direction to the declared type; nothing else does.
		if !channelNarrowing(element, slot.typ) {
			return false
		}
		proof.narrowed = true
	}
	if !isInteger(a.evidence.typeOf(index.Index)) || !proof.accept(a.classifyExpr(index.Index)) {
		return false
	}
	proof.indexed = true
	if slot.kind != slotString {
		proof.indexedElement = true
	}
	return true
}
