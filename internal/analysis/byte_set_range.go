package analysis

import (
	"go/ast"
	gobconstant "go/constant"
	"go/token"
	"go/types"
	"math"
	"slices"
)

// One guard over the element decides whether the scan steps over a byte or hands the
// index back, so the declaration's inclusive time is two families and not one: a byte
// the guard admits ends the scan at once, and skipped bytes each cost one fixed step
// until the input runs out and the closing return runs.
const byteSetRangeCause = "a byte range can stop at the first byte its guard admits, so the declaration has " +
	"separate best and worst cases"

// byteValues is how many values one byte can hold, which is the whole domain a byte
// guard partitions.
const byteValues = 256

// byteSet states, for every one of the 256 byte values, whether the guard skips it.
//
// A []byte holds no value outside that domain, so the table is complete and the two
// families a guard partitions an input into are read straight off it: the values it
// skips, which the scan steps over, and the values it admits, which end the scan. No
// delimiter set, no operator spelling and no result value takes part, so one proof
// covers every guard of this shape.
type byteSet [byteValues]bool

// bothReachable reports whether the guard skips some byte value and admits another.
//
// Both halves are the premise the two cases rest on. A guard that skips every byte
// leaves no front hit to state and one that admits every byte leaves no exhaustion,
// so each states a single family rather than two and falls outside this rule.
func (s byteSet) bothReachable() bool {
	skips, admits := false, false
	for _, value := range s {
		skips, admits = skips || value, admits || !value
	}
	return skips && admits
}

// byteSetFacts proves the two cases of one byte set scan. The direction is read from
// the loop that opens the body, a range walk or a reverse indexed walk, and everything
// after the traversal is shared: the skip shape handing back the index, the guard's
// partition of the byte values, the fallback and the size symbol.
//
// A range walk states an established pair unless its exhaustion reads the built-in
// len, which is that direction's own second certainty. A reverse walk reads the
// built-in len in its own header, so it is conditional on that read even in package
// mode and admits only a literal fallback. Both directions witness their two outcomes
// at every positive length, and neither claims a comparison count because the guard
// short circuits.
func (a *analyzer) byteSetFacts(declaration *ast.FuncDecl) (classification, bool) {
	if !a.searchDeclarationReady(declaration) || !a.resultIsPlainInt(declaration) {
		return classification{}, false
	}
	body := declaration.Body.List
	if len(body) != 2 {
		return classification{}, false
	}
	scan, ok := a.byteSetTraversal(declaration, body)
	if !ok {
		return classification{}, false
	}
	// The bare continue is what makes this the skip shape: the guard's own branch is
	// the continue, and the return that follows it is the match.
	if a.objectOf(scan.match.Results[0]) != scan.index {
		return classification{}, false
	}
	sets, ok := a.guardByteSet(scan.guard.Cond, scan.element)
	if !ok || !sets.bothReachable() || !constantPerExecution(a.classifyExpr(scan.guard.Cond)) {
		return classification{}, false
	}
	// Only the range's own second certainty reads the built-in len in the fallback;
	// the reverse direction already carries that read in its header.
	readsLength, ok := a.byteSetFallback(body[1], scan.values)
	if !ok || (scan.reverse && readsLength) {
		return classification{}, false
	}
	symbol, ok := byteSetSymbol(declaration, scan.index, scan.element)
	if !ok {
		return classification{}, false
	}
	if scan.reverse {
		return searchClassification(byteSetReverseCases(scan.values, symbol), byteSetReverseReason,
			byteSetReverseCause), true
	}
	// The range reason, and not one of this rule's own: the pair is established
	// for a literal fallback and conditional for a len one, and the reason is
	// printed beside both.
	return searchClassification(byteSetRangeCases(scan.values, symbol, readsLength), rangeSearchReason,
		byteSetRangeCause), true
}

// byteSetScan is the traversal a byte set proof opens with: the parameter the scan
// reads, the guard's element, the index the match hands back, the skip guard and the
// return that follows it, and whether the walk runs downward from the built-in len.
type byteSetScan struct {
	values, element, index *types.Var
	guard                  *ast.IfStmt
	match                  *ast.ReturnStmt
	reverse                bool
}

// byteSetTraversal reads the loop that opens a byte set body and reports the objects
// the shared proof needs from it. Each direction keeps its own setup: a range pairs a
// fresh index and element and denotes its []byte parameter by the range's own
// expression, allowing further fields the proof cannot reach, while a reverse walk
// requires the exact signature its header's length read cites.
func (a *analyzer) byteSetTraversal(declaration *ast.FuncDecl, body []ast.Stmt) (byteSetScan, bool) {
	switch loop := body[0].(type) {
	case *ast.RangeStmt:
		if loop.Tok != token.DEFINE || loop.Key == nil || loop.Value == nil {
			return byteSetScan{}, false
		}
		values, ok := a.byteSetRangeInput(declaration, loop)
		if !ok {
			return byteSetScan{}, false
		}
		// The element kind comes from the byte range strategy; the pair itself is
		// proved here and not by that rule, whose keyed shape this guard is not.
		index, element, ok := a.rangeSearchVariables(loop, SearchByteRange)
		if !ok || index.Name() == values.Name() || element.Name() == values.Name() {
			return byteSetScan{}, false
		}
		guard, branch, match, ok := guardBody(loop.Body)
		if !ok || branch == nil {
			return byteSetScan{}, false
		}
		return byteSetScan{values: values, element: element, index: index, guard: guard, match: match}, true
	case *ast.ForStmt:
		return a.byteSetReverseTraversal(declaration, loop)
	}
	return byteSetScan{}, false
}

// byteSetRangeInput resolves the parameter one byte set scan ranges over: the one
// field whose plainly spelled []byte denotes the object the range's own expression
// names, so a same-spelled local, a package variable, a named slice type and another
// slice are each refused by identity rather than by spelling.
//
// The declaration may carry further fields this scan ignores, including a blank one,
// because the element, the guard, the index the scan hands back and the closing return
// are all that the proof reads and none of them can reach another field.
func (a *analyzer) byteSetRangeInput(declaration *ast.FuncDecl, loop *ast.RangeStmt) (*types.Var, bool) {
	scanned := a.objectOf(loop.X)
	if scanned == nil || scanned.Name() == "_" {
		return nil, false
	}
	for _, field := range declaration.Type.Params.List {
		if !a.isPlainByteSlice(field.Type) {
			continue
		}
		for _, name := range field.Names {
			if a.objectOf(name) == scanned {
				return scanned, true
			}
		}
	}
	return nil, false
}

// byteSetSymbol chooses the size symbol the cases and the dimension name.
//
// Every name the signature gives is taken beside the two loop variables, so the size
// never bears a name the declaration already spends. A signature wide enough to
// exhaust the symbol list states no cases rather than a size that collides.
func byteSetSymbol(declaration *ast.FuncDecl, index, element *types.Var) (string, bool) {
	taken := []string{index.Name(), element.Name()}
	for _, field := range declaration.Type.Params.List {
		for _, name := range field.Names {
			taken = append(taken, name.Name)
		}
	}
	symbol := searchSymbolFor(taken...)
	return symbol, !slices.Contains(taken, symbol)
}

// byteSetFallback checks the statement the exhaustion path ends with and reports
// whether it reads the built-in length.
//
// Two forms are admitted. The built-in len over this very parameter, read by object
// identity, is the one built-in read the pair can carry as a precondition, and it is
// conditional outside a settled context because a sibling file can shadow the name.
// A plain integer literal, negated or not, reads no input at all and leaves the pair
// established; the checker has already held it assignable to the plain int result, so
// a literal that does not fit is a type error this rule never reaches. An index, a
// call, a conversion, a variable and every other expression are refused: a fallback
// that can trap or that reads storage outside this parameter states neither family.
func (a *analyzer) byteSetFallback(statement ast.Stmt, values *types.Var) (bool, bool) {
	returnStatement, ok := statement.(*ast.ReturnStmt)
	if !ok || len(returnStatement.Results) != 1 {
		return false, false
	}
	result := returnStatement.Results[0]
	if a.indexedLengthGuard(result, values) {
		return true, true
	}
	return false, plainIntegerLiteral(result)
}

// plainIntegerLiteral reports whether one expression is an integer literal, or its
// negation, and nothing else.
func plainIntegerLiteral(expr ast.Expr) bool {
	switch node := ast.Unparen(expr).(type) {
	case *ast.BasicLit:
		return node.Kind == token.INT
	case *ast.UnaryExpr:
		literal, ok := ast.Unparen(node.X).(*ast.BasicLit)
		return node.Op == token.SUB && ok && literal.Kind == token.INT
	}
	return false
}

// guardByteSet decides, for every byte value, whether one guard skips it, and reports
// whether the guard is one this rule admits at all.
//
// A term is an equality or an inequality between the element and one literal, and a
// compound is two decided terms joined by && or || under any number of parentheses.
// Nothing is evaluated against a running input: the answer is read off the literals,
// so the table is exact for every input at once.
//
// Both sides of a compound are always decided. A short circuit hides which term the
// byte reaches at run time, so a guard that spells a term this rule does not read
// states no exact set: the shape is refused even where the unread term sits behind one
// that already decides the outcome.
func (a *analyzer) guardByteSet(condition ast.Expr, element *types.Var) (byteSet, bool) {
	binary, ok := ast.Unparen(condition).(*ast.BinaryExpr)
	if !ok {
		return byteSet{}, false
	}
	switch binary.Op {
	case token.LAND, token.LOR:
		left, ok := a.guardByteSet(binary.X, element)
		if !ok {
			return byteSet{}, false
		}
		right, ok := a.guardByteSet(binary.Y, element)
		if !ok {
			return byteSet{}, false
		}
		for index := range left {
			if binary.Op == token.LAND {
				left[index] = left[index] && right[index]
			} else {
				left[index] = left[index] || right[index]
			}
		}
		return left, true
	case token.EQL, token.NEQ:
		return a.literalByteSet(binary, element)
	}
	return byteSet{}, false
}

// literalByteSet decides one equality or inequality term over the element.
//
// Exactly one side may denote the element, so a term comparing the element with
// itself and one comparing two other objects are both refused, and the other side has
// to be a literal this rule can read as a byte.
func (a *analyzer) literalByteSet(term *ast.BinaryExpr, element *types.Var) (byteSet, bool) {
	left, right := a.objectOf(term.X) == element, a.objectOf(term.Y) == element
	if left == right {
		return byteSet{}, false
	}
	other := term.Y
	if right {
		other = term.X
	}
	value, ok := a.byteLiteral(other)
	if !ok {
		return byteSet{}, false
	}
	var set byteSet
	for index := range set {
		// An equality skips the one byte it names and admits every other one, and
		// an inequality does the reverse, so one term alone reaches both families.
		set[index] = (index == value) == (term.Op == token.EQL)
	}
	return set, true
}

// byteLiteral reads one guard operand as a byte value, admitting only an integer or a
// rune literal the checker resolved to a constant inside the byte range.
//
// A named constant, a conversion and every other expression are refused, so a value
// that would reach the guard through a declaration, an alias or a constant the checker
// faulted states nothing here. The range is the domain of the type the element holds:
// a literal outside it cannot be compared with a byte, and the checker reports that
// before this rule reads anything.
func (a *analyzer) byteLiteral(expr ast.Expr) (int, bool) {
	literal, ok := ast.Unparen(expr).(*ast.BasicLit)
	if !ok || (literal.Kind != token.INT && literal.Kind != token.CHAR) {
		return 0, false
	}
	value := a.evidence.types[expr].Value
	if value == nil || value.Kind() != gobconstant.Int {
		return 0, false
	}
	number, ok := gobconstant.Int64Val(value)
	if !ok || number < 0 || number > math.MaxUint8 {
		return 0, false
	}
	return int(number), true
}

// byteSetRangeCases states the two cases of one proved byte set scan.
//
// The range itself reads only the descriptor, so a literal fallback leaves the pair
// established and states no precondition, while the fallback that reads the built-in
// len of the same parameter makes both cases conditional on that one name. The record
// carries which of the two it proved, so the gate can hold the certainty and the
// stated precondition to the read that motivates them.
func byteSetRangeCases(values *types.Var, symbol string, readsLength bool) SearchCases {
	pair := searchCasesPair(SearchByteSetRange, byteLengthDimension(values, symbol),
		SearchCase{Evidence: byteSetBestEvidence(values.Name()), Reason: byteSetBestReason()},
		SearchCase{Growth: GrowthLinear, Expression: linearExpression(symbol),
			Evidence: byteSetWorstEvidence(values.Name(), symbol, readsLength),
			Reason:   byteSetWorstReason()})
	pair.LengthRead = readsLength
	if !readsLength {
		pair.Certainty = CertaintyEstablished
		pair.Assumptions = nil
	}
	return pair
}

// byteSetBestEvidence names the facts behind the front hit and behind the empty input:
// the fixed setup, one step for a slice that hits at its front, and the closing return
// an empty input still runs. No clause calls one input cheaper than another and none
// counts comparisons, which the short circuiting guard leaves to the byte.
func byteSetBestEvidence(input string) []string {
	return []string{
		"the range reads the " + input + " descriptor once, and that one fixed setup is paid at every length",
		"a slice whose first byte the guard admits hands back its index after one step, whatever follows it",
		"an empty or nil slice runs no step at all, and still runs the closing return, which is constant work",
	}
}

// byteSetWorstEvidence names the facts behind the exhaustion: a witness at every
// length that skips all of it, one that hits only at the last byte, the constant work
// of one step, and the closing return.
//
// No clause counts comparisons. The guard short circuits, so one step performs a
// number of comparisons the byte decides, and the linear term counts steps over bytes
// rather than comparisons over the guard's terms.
func byteSetWorstEvidence(input, symbol string, readsLength bool) []string {
	evidence := []string{
		"the guard skips some byte values, so a slice of nothing but skipped bytes runs one step per byte and " +
			"reaches the closing return only after all of them, at every length",
		"the guard admits some byte values too, so a slice whose earlier bytes are all skipped and whose last byte " +
			"is admitted hands back its index at the last position, after one step per byte",
		"the range reads the descriptor once and walks the bytes in order, so one step is one byte and no byte is " +
			"visited twice, which makes " + symbol + " steps the count over " + symbol + " bytes",
		"one step is one guard over one byte joined by a fixed number of constant-width comparisons, so every step " +
			"costs constant work whatever the short circuiting decides, and no exact comparison count is claimed",
	}
	if readsLength {
		return append(evidence, "the closing return reads the predeclared len of this same "+input+
			" parameter, which is the one built-in read the pair carries as a precondition")
	}
	return append(evidence, "the closing return hands back one literal and reads no input, so no built-in name is "+
		"read on this path and the descriptor read above is the only one")
}

func byteSetBestReason() string {
	return "a byte the guard admits at the front ends the scan after one step, and an empty or nil input runs " +
		"the closing return after the setup"
}

func byteSetWorstReason() string {
	return "a hit at the last byte or no hit at all requires a full scan of the input"
}

// One reverse indexed scan reads the byte at its own index, starting one below the
// built-in len and stepping down, and the same membership guard decides whether that
// byte ends the scan or the index steps one further down. The two families are the ones
// the guard partitions the byte values into, read from the far end this time: a byte the
// guard admits at the last position ends the scan at once, and skipped bytes each cost
// one fixed step until the index runs below zero and the closing return runs.
const byteSetReverseCause = "a reverse byte scan can stop at the first byte its guard admits from the end, so " +
	"the declaration has separate best and worst cases"

// byteSetReverseReason states the same refusal the range states in its own words: the
// scan stops where the guard first admits a byte, so the inclusive time depends on
// where that byte sits and no single tight bound covers every input.
const byteSetReverseReason = "the rightmost byte the guard admits can stop the scan early, so no single tight " +
	"bound covers every input"

// byteSetReverseTraversal reads the reverse walk's own setup. The signature is the
// exact one the header cites: one plainly spelled []byte field under one nonblank
// name and one plain int result the predeclaredIntResult check pins by object
// identity, so the size the cases cite has a name to cite and neither the built-in
// the header reads nor the type of the result it hands back can be shadowed. The
// header is the reverse indexed sum's own, which proves the fresh index starts at
// exactly the built-in len of this one parameter minus the literal one, that its
// guard admits exactly the nonnegative integers and that each pass steps that same
// index down by one at constant cost. The signedness is this direction's own
// premise: only signed storage reaches -1 from zero and stops.
func (a *analyzer) byteSetReverseTraversal(declaration *ast.FuncDecl, loop *ast.ForStmt) (byteSetScan, bool) {
	if declaration.Name.Name == "_" || loop.Body == nil || !a.predeclaredIntResult(declaration) {
		return byteSetScan{}, false
	}
	values, ok := a.byteSetReverseInput(declaration)
	if !ok {
		return byteSetScan{}, false
	}
	index, ok := a.indexedInclusiveHeader(loop, values)
	if !ok || index.Name() == values.Name() || !isSignedInteger(index.Type()) {
		return byteSetScan{}, false
	}
	element, guard, match, ok := a.reverseSkipBody(loop.Body, values, index)
	if !ok {
		return byteSetScan{}, false
	}
	return byteSetScan{values: values, element: element, index: index, guard: guard, match: match,
		reverse: true}, true
}

// byteSetReverseInput resolves the one parameter a reverse byte set scan indexes:
// the exact single field the header's length read cites, a plainly spelled []byte
// under one nonblank name. A named slice type, an alias and an extra field of any
// type are each refused.
func (a *analyzer) byteSetReverseInput(declaration *ast.FuncDecl) (*types.Var, bool) {
	fields := declaration.Type.Params.List
	if len(fields) != 1 || !a.isPlainByteSlice(fields[0].Type) {
		return nil, false
	}
	variable, ok := a.searchParameter(fields[0])
	if !ok || variable.Name() == "_" {
		return nil, false
	}
	return variable, true
}

// predeclaredIntResult reports whether the declaration's one result is written as
// plain int whose spelling denotes the universe's own int object.
//
// The shared result check unaliases the resolved type instead of looking the
// spelling up, so the spelling alone would also carry a declaration that reuses
// the int name. This direction hands the countdown index back as its result, so
// the object is looked up by its literal name in the universe, which refuses a
// same-package declaration substituting the name, the way the plain byte
// spellings do.
func (a *analyzer) predeclaredIntResult(declaration *ast.FuncDecl) bool {
	results := declaration.Type.Results
	if results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 {
		return false
	}
	ident, ok := results.List[0].Type.(*ast.Ident)
	return ok && ident.Name == "int" && a.evidence.object(ident) == types.Universe.Lookup("int")
}

// reverseSkipBody reads the body of one reverse byte set scan: the shared fresh byte
// read of this pass's byte, followed by the shared guardBody decision over the
// statements that follow it, which has to be the skip form. The guard's own branch is
// the bare continue, so a skipped byte steps the index down and the return that
// follows the guard is the hit.
func (a *analyzer) reverseSkipBody(body *ast.BlockStmt, input, index *types.Var) (*types.Var, *ast.IfStmt,
	*ast.ReturnStmt, bool) {
	list := body.List
	if len(list) < 2 || len(list) > 3 {
		return nil, nil, nil, false
	}
	element, ok := a.freshIndexedByte(list[0], body, input, index)
	if !ok {
		return nil, nil, nil, false
	}
	// The fresh read is the body's own first statement, and the shared structural
	// decision reads only the statements it is handed, so it runs over the rest of
	// the body verbatim rather than over a rewrite of it.
	guard, branch, match, ok := guardBody(&ast.BlockStmt{List: list[1:]})
	if !ok || branch == nil {
		return nil, nil, nil, false
	}
	return element, guard, match, true
}

// byteSetReverseCases states the two cases of one proved reverse byte set scan.
//
// The header reads the built-in len, so the pair is the conditional family searchCasesPair
// states by default and carries that one precondition. Nothing here records a length
// read of its own: the read is the scan's own starting point, not a separate fact about
// one path.
func byteSetReverseCases(values *types.Var, symbol string) SearchCases {
	return searchCasesPair(SearchByteSetReverse, byteLengthDimension(values, symbol),
		SearchCase{Evidence: byteSetReverseBestEvidence(values.Name()), Reason: byteSetReverseBestReason()},
		SearchCase{Growth: GrowthLinear, Expression: linearExpression(symbol),
			Evidence: byteSetReverseWorstEvidence(values.Name(), symbol), Reason: byteSetReverseWorstReason()})
}

// byteSetReverseBestEvidence names the facts behind the hit at the last position and
// behind the empty input: the fixed setup of the header, the first step a last-position
// hit costs, and the closing return a nil or empty input still runs. No clause calls
// one input cheaper than another, counts comparisons, or states the scan's direction.
func byteSetReverseBestEvidence(input string) []string {
	return []string{
		"the header reads the built-in len of the " + input + " once, and that one fixed setup is paid at every " +
			"length",
		"if the guard admits the last byte the scan hands that index back in the first step, whatever precedes it",
		"a nil or empty input runs no step at all and still runs the closing return, which is constant work",
	}
}

// byteSetReverseWorstEvidence names the facts behind the exhaustion: the two witnesses,
// the countdown that makes one step one position and bounds an exhausted scan, the
// constant work of one step and the precondition the header's len read states. The
// direction and the exact step count belong here and only here, because they explain
// why the exhaustion is linear.
func byteSetReverseWorstEvidence(input, symbol string) []string {
	return []string{
		"the guard skips some byte values, so an input of nothing but skipped bytes runs one step per position and " +
			"reaches the closing return at every length",
		"the guard admits some byte values too, so if only the first position is admitted, the scan reaches it " +
			"after one step per position",
		"the signed index starts at the predeclared len(" + input + ") - 1 and steps down by one, so every read is " +
			"in bounds and exhaustion takes exactly " + symbol + " steps to reach -1, including zero steps on " +
			"empty input",
		"one step is one guard over one byte joined by a fixed number of constant-width comparisons, so every step " +
			"costs constant work and no exact comparison count is claimed",
		"the header's built-in len read of this same " + input + " is the one name both cases depend on, and " +
			"nothing here settles it",
	}
}

func byteSetReverseBestReason() string {
	return "if the guard admits the last byte the scan returns in the first step, and a nil or empty input runs " +
		"no step at all"
}

func byteSetReverseWorstReason() string {
	return "a hit only at the first byte or no hit at all requires a full scan of the input"
}
