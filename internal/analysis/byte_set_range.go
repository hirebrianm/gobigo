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

// byteSetRangeFacts proves the two cases of one byte range whose guard skips a set of
// byte values and hands back the index of the first byte it does not name.
//
// Both outcomes are witnessed at every positive length, which is what makes the two
// families independent of the input: a skipped prefix of any length only lengthens the
// worst scan, and a front hit ends the scan in one step at any length. An empty input
// pays the setup and the closing return, which the best case states with them.
//
// One proof covers every guard of this shape, because neither the delimiters, nor the
// operator each guard is written with, nor the value the closing return hands back
// takes part in it. What the proof reads is the partition the guard makes of the byte
// values, the fact that the scan walks each byte of this one parameter exactly once,
// and the one built-in read the closing return may make.
//
// Every premise is checked on this declaration. It is a free function without a
// receiver or type parameters that the checker reported no problem inside, with one
// plainly spelled []byte parameter the range's own expression denotes by object, a
// fresh index and a fresh byte element that bear neither that parameter's name, and one
// result written as plain int. The body is that range and one closing return, the
// range's body is the shared skip shape handing back that very index, and its guard
// partitions the byte values and is also costed as a constant per execution. Further
// parameters are allowed, including an unused callback, because nothing the proof reads
// can reach them; a loop variable may bear the name of one of those unused fields,
// because the range declares it fresh and the proof reads only its own objects.
func (a *analyzer) byteSetRangeFacts(declaration *ast.FuncDecl) (SearchCases, bool) {
	if !a.searchDeclarationReady(declaration) || !a.resultIsPlainInt(declaration) {
		return SearchCases{}, false
	}
	body := declaration.Body.List
	if len(body) != 2 {
		return SearchCases{}, false
	}
	loop, ok := body[0].(*ast.RangeStmt)
	if !ok || loop.Tok != token.DEFINE || loop.Key == nil || loop.Value == nil {
		return SearchCases{}, false
	}
	values, ok := a.byteSetRangeInput(declaration, loop)
	if !ok {
		return SearchCases{}, false
	}
	// The element kind comes from the byte range strategy; the pair itself is proved
	// here and not by that rule, whose keyed shape this guard is not.
	index, element, ok := a.rangeSearchVariables(loop, SearchByteRange)
	if !ok || index.Name() == values.Name() || element.Name() == values.Name() {
		return SearchCases{}, false
	}
	// The bare continue is what makes this the skip shape: the guard's own branch is
	// the continue, and the return that follows it is the match.
	guard, branch, match, ok := guardBody(loop.Body)
	if !ok || branch == nil || a.objectOf(match.Results[0]) != index {
		return SearchCases{}, false
	}
	sets, ok := a.guardByteSet(guard.Cond, element)
	if !ok || !sets.bothReachable() || !constantPerExecution(a.classifyExpr(guard.Cond)) {
		return SearchCases{}, false
	}
	readsLength, ok := a.byteSetFallback(body[1], values)
	if !ok {
		return SearchCases{}, false
	}
	symbol, ok := byteSetSymbol(declaration, index, element)
	if !ok {
		return SearchCases{}, false
	}
	return byteSetRangeCases(values, symbol, readsLength), true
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
