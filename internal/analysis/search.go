package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"
)

// Internal labels for the two cases of a search.
const (
	searchBest  = "best"
	searchWorst = "worst"
)

const searchScope = "per invocation of this declaration"

// Indexed scans and binary searches call len, which another file can
// shadow. A range scan reads the descriptor directly.
const searchAssumption = lenNamedShadowAssumption

// Match these exact integer literals in the syntax tree.
const (
	searchStart = "0"
	searchUnit  = "1"
)

// An enclosing operation reports the root cause of the indexed scan.
const searchCause = "the inclusive time of a first-match scan has two separate conditional cases and no " +
	"single tight bound"

// Only the individual cases carry bounds for this scan.
const searchReason = "the scan stops at the first match, so its inclusive time depends on where the target " +
	"is and is stated as two separate conditional cases rather than as one tight bound"

// At most six names are taken by the parameters, endpoints, midpoint and the
// accumulator of a first- or last-occurrence search.
var searchSymbols = []string{"n", "m", "N", "M", "k", "L", "S"}

// searchSymbolFor chooses a size symbol distinct from the source variables.
func searchSymbolFor(taken ...string) string {
	for _, symbol := range searchSymbols {
		if !slices.Contains(taken, symbol) {
			return symbol
		}
	}
	// At most six objects are ever taken, so this fallback is unreachable.
	return searchSymbols[len(searchSymbols)-1]
}

// Cases returns a validated pair only for a named declaration without
// a single time bound. Range scans establish both cases. Indexed and
// binary searches depend on the predeclared len.
func (r Result) Cases() *SearchCases {
	if r.Search == nil || r.Kind != TargetFunction || strings.TrimSpace(r.Name) == "" ||
		r.Time.Supported() || !r.Search.Valid() {
		return nil
	}
	return r.Search
}

// FirstMatchWork returns the conditional statement counts of one proved first-match
// indexed scan, or nil when the result carries none.
//
// The counts belong to the statement nodes of the scan — its loop, its single
// guard test, the match return, and for the skip form the bare continue between
// them — and to no other target. The scan is the int pair or a byte pair
// handing its index back. The gate revalidates the whole claim before it
// reads: the result must be a statement whose target is the very node this work
// recorded for those counts, the pair the work links must still be a valid
// SearchScan or SearchByteScan proof of the very size the counts state, and the
// recorded statements must still form the proved shape, re-extracted from the
// live tree and compared field by field. A result assembled outside the
// analyzer, a zero Result, a retargeted copy and a record whose parent evidence
// was retargeted or corrupted all read nil. The assumptions are restated from
// the linked pair on every read, so the package scoping of the pair's wording
// reaches the counts with it.
func (r Result) FirstMatchWork() *FirstMatchWork {
	work := r.firstMatch
	if work == nil || work.cases == nil {
		return nil
	}
	if r.Kind != TargetStatement || r.Target == nil || r.Target.Node != work.statement {
		return nil
	}
	if (work.cases.Strategy != SearchScan && work.cases.Strategy != SearchByteScan) ||
		!work.cases.Valid() || !work.proved() {
		return nil
	}
	if work.Size != work.cases.Size {
		return nil
	}
	counts := *work
	counts.Assumptions = slices.Clone(work.cases.Assumptions)
	return &counts
}

// proved checks that the recorded statements still form the shape the counts were
// proved for: it re-extracts the shape from the very loop node the proof recorded
// and compares it field by field, so the loop, its single if, the match return,
// the guard's operator and — for the skip form — the bare continue must all still
// be the nodes the proof recorded with the operator it recorded.
func (w *FirstMatchWork) proved() bool {
	extracted, ok := firstMatchBody(w.shape.loop)
	return ok && extracted == w.shape
}

// Operator reports the condition operator the scan's single guard compares with:
// token.EQL for the equality form that returns the index on a match, token.NEQ for
// the skip form that continues on a mismatch and returns the index after the guard.
// It lets a reader tell the inequality guard and its continue from the equality
// guard and the match return, which otherwise share their count fields.
func (w *FirstMatchWork) Operator() token.Token {
	return w.shape.op
}

// Continues reports whether this record counts the skip form's bare continue, the
// branch statement that skips a mismatch before the match return. It is false for
// the equality guard, the inequality guard and the match return, so a reader can
// tell the continue's executions from the match return's without reading the text.
func (w *FirstMatchWork) Continues() bool {
	return w.shape.branch != nil && w.statement == ast.Node(w.shape.branch)
}

// Valid checks the size, bounds and evidence together. Each strategy determines
// the worst growth and whether the cases require the built-in len assumption.
func (f SearchCases) Valid() bool {
	if f.Scope != searchScope || !f.Best.valid(searchBest, GrowthConstant, "1") {
		return false
	}
	if f.Strategy == SearchRuneRange || f.Strategy == SearchPalindrome ||
		f.Strategy == SearchByteScan || f.Strategy == SearchByteRange ||
		f.Strategy == SearchByteSetRange || f.Strategy == SearchTrim {
		if !validByteLengthDimension(f.Size) {
			return false
		}
	} else if !plausibleDimension(f.Size) {
		return false
	}
	var growth Growth
	var expression string
	switch f.Strategy {
	case SearchScan, SearchRange, SearchRuneRange, SearchPalindrome, SearchByteScan, SearchByteRange,
		SearchByteSetRange, SearchTrim, SearchGuardedScan:
		growth, expression = GrowthLinear, linearExpression(f.Size.Symbol)
	case SearchBisect:
		growth, expression = GrowthLogarithmic, binarySearchWorstExpression(f.Size.Symbol)
	default:
		return false
	}
	if !f.Worst.valid(searchWorst, growth, expression) || f.Best.Expression == f.Worst.Expression {
		return false
	}
	if f.LengthRead && f.Strategy != SearchByteSetRange {
		return false
	}
	// A guarded trim exit reads the built-in len after the loop and returns the
	// predeclared nil, so the pair carries the two preconditions in the order the
	// analysis states them. Only the file's pair and the package's pair exist, so a
	// pair that mixes the two wordings matches neither. No other strategy states a
	// nil exit, so the flag admits no other proof.
	if f.NilReturn {
		if f.Strategy != SearchTrim || f.Certainty != CertaintyConditional || len(f.Assumptions) != 2 {
			return false
		}
		return (f.Assumptions[0] == lenNamedShadowAssumption && f.Assumptions[1] == nilShadowAssumption) ||
			(f.Assumptions[0] == packageLenNamedShadowAssumption && f.Assumptions[1] == packageNilShadowAssumption)
	}
	// A byte set range reads the descriptor itself, so it joins the established
	// family unless its exhaustion fallback reads the built-in len, which puts it
	// with the conditional ones. The recorded read and the stated precondition
	// therefore have to agree in both directions.
	if f.Strategy.readsDescriptorDirectly() || (f.Strategy == SearchByteSetRange && !f.LengthRead) {
		return f.Certainty == CertaintyEstablished && len(f.Assumptions) == 0
	}
	return f.Certainty == CertaintyConditional && len(f.Assumptions) == 1 &&
		isLenNamedShadowAssumption(f.Assumptions[0])
}

// A range reads the descriptor even if another file shadows len. A guarded scan's
// size is that same descriptor: its scanning path is a range over the parameter, or
// one call handing that parameter to a helper that ranges over it.
func (s SearchStrategy) readsDescriptorDirectly() bool {
	return s == SearchRange || s == SearchRuneRange || s == SearchByteRange || s == SearchGuardedScan
}

// Check the expected bound and require evidence and a reason.
func (c SearchCase) valid(caseName string, growth Growth, expression string) bool {
	if c.Case != caseName || c.Kind != Theta || c.Growth != growth || c.Expression != expression {
		return false
	}
	return hasEvidence(c.Evidence) && strings.TrimSpace(c.Reason) != ""
}

// rangeSearchSpaceFact is the clause a proved range search adds to the two storage
// facts every fixedLocalSpace record carries. A range may copy an element and the
// descriptors pass by value, so the clause names the bounded live state without
// claiming the input is never copied, and claims no identity for the source
// variables across iterations.
const rangeSearchSpaceFact = "the scan keeps only a fixed number of scalar values live and never duplicates " +
	"the input backing storage, even with an early return or rune decoding"

// fixedStringSearchSpaceFact is the clause a proved fixed-string index search
// adds to the two storage facts every fixedLocalSpace record carries. The range
// reads each element as a string descriptor and the match hands back one
// integer, so the clause names the fixed-width index and the descriptor without
// claiming anything about what copies the payload elsewhere, and claims no
// identity for the source variables across iterations.
const fixedStringSearchSpaceFact = "the scan keeps only a fixed-width index and one string descriptor live and " +
	"never duplicates the input backing storage or copies the payload behind a descriptor, even with an early return"

// Only a matching declaration can carry cases. Its single time stays unknown.
func (a *analyzer) searchCase(declaration *ast.FuncDecl) (classification, bool) {
	if fact, ok := a.searchFacts(declaration); ok {
		return searchClassification(fact, searchReason, searchCause), true
	}
	if fact, ok := a.binarySearchFacts(declaration); ok {
		return searchClassification(fact, binarySearchReason, binarySearchCause), true
	}
	if fact, ok := a.rangeSearchFacts(declaration); ok {
		class := searchClassification(fact, rangeSearchReason, rangeSearchCause)
		class.space = fixedLocalSpace(rangeSearchSpaceFact)
		return class, true
	}
	if fact, ok := a.byteSetRangeFacts(declaration); ok {
		// The range reason, and not one of this rule's own: the pair is established
		// for a literal fallback and conditional for a len one, and the reason is
		// printed beside both.
		return searchClassification(fact, rangeSearchReason, byteSetRangeCause), true
	}
	// One entry carries both first-match string rules: the selection handing
	// back an existing string and the index search handing back a position,
	// each with its own reason and the search's own storage clause.
	if class, ok := a.stringSelectionFacts(declaration); ok {
		return class, true
	}
	if fact, ok := a.palindromeSearchFacts(declaration); ok {
		return searchClassification(fact, palindromeSearchReason,
			"a byte palindrome scan can stop before reaching the middle"), true
	}
	if fact, ok := a.trimSearchFacts(declaration); ok {
		return searchClassification(fact, trimSearchReason, trimSearchCause), true
	}
	if fact, ok := a.guardedScanFacts(declaration); ok {
		return searchClassification(fact, guardedScanReason, guardedScanCause), true
	}
	return classification{}, false
}

// Take the address of a successful match here so failed candidates can stay on the stack.
func searchClassification(fact SearchCases, reason, cause string) classification {
	return classification{reason: reason, cause: cause, search: &fact}
}

// searchFacts matches this indexed scan by object identity.
//
//	func FirstIndex(values []int, target int) int {
//	    for i := 0; i < len(values); i++ {
//	        if values[i] == target { return i }
//	    }
//	    return -1
//	}
//
// The two-statement body excludes extra work and changes to the inputs.
// Only a non-generic free function with one unnamed result qualifies, over the
// int pair ([]int, int), the byte pair ([]byte, byte) or (string, byte). For
// all three the result may be the int index or the predeclared bool: the match
// returns the index or the predeclared true, and the miss returns -1 or the
// predeclared false.
func (a *analyzer) searchFacts(declaration *ast.FuncDecl) (SearchCases, bool) {
	if declaration == nil || declaration.Recv != nil || declaration.Body == nil ||
		declaration.Type.TypeParams != nil || a.declarationHasProblems(declaration) {
		return SearchCases{}, false
	}
	values, target, strategy, ok := a.searchScanShape(declaration)
	if !ok {
		return SearchCases{}, false
	}
	body := declaration.Body.List
	if len(body) != 2 {
		return SearchCases{}, false
	}
	loop, ok := body[0].(*ast.ForStmt)
	if !ok {
		return SearchCases{}, false
	}
	// Check the fresh zero-based index, unit increment and constant-cost
	// guard against the built-in len of this parameter.
	index, ok := a.searchHeader(loop, values)
	if !ok {
		return SearchCases{}, false
	}
	// The result shape fixes what the match must hand back and the miss
	// statement must agree with it. This scan reads its element at the index,
	// so it pairs no element of its own.
	match := a.scanMatchResult(declaration, index, nil, body[1])
	if match == nil {
		return SearchCases{}, false
	}
	if !a.searchGuard(loop.Body, values, target, index, match) {
		return SearchCases{}, false
	}
	// A string parameter reads its bytes, and the evidence has to name that.
	fromString := types.Unalias(values.Type()) == types.Typ[types.String]
	symbol := searchSymbolFor(values.Name(), target.Name(), index.Name())
	fact := searchScanCases(values, strategy, fromString, match == index, symbol)
	// The statement counts describe one narrower shape than the pair: the int pair
	// or a byte pair handing back its index, over a loop body that is exactly the
	// one if and, in the skip form, the bare continue with the match return right
	// after it. A byte comparison advances exactly one index per mismatch even
	// within UTF-8, so the proved byte scan performs the same statement work the
	// int scan does over its size in bytes. The record is keyed by the declaration,
	// and add indexes the counts when it appends this declaration's result.
	if (strategy == SearchScan || strategy == SearchByteScan) && match == index {
		if shape, ok := firstMatchBody(loop); ok {
			if a.scanShapes == nil {
				a.scanShapes = map[*ast.FuncDecl]firstMatchShape{}
			}
			a.scanShapes[declaration] = shape
		}
	}
	return fact, true
}

// firstMatchShape is the proved shape the conditional statement counts describe:
// the scan's loop, the single if guarding the match, the return handing the index
// back, the operator the guard compares with and — for the skip form only — the
// bare continue that skips a mismatch. It is comparable, so a read re-extracts the
// shape from the live tree and compares it field by field to revalidate the counts.
type firstMatchShape struct {
	loop   *ast.ForStmt
	guard  *ast.IfStmt
	match  *ast.ReturnStmt
	op     token.Token
	branch *ast.BranchStmt
}

// firstMatchBody is the shape the statement counts describe: a loop body that is
// exactly the equality form's one if, or the skip form's if-over-continue with the
// match return following it. The equality form is one if with no initializer or
// else whose body is exactly one return and whose guard tests ==; the skip form is
// an if with no initializer or else whose body is exactly one bare unlabeled
// continue, whose guard tests !=, and whose second statement is the return. A
// second statement elsewhere, a break, an initializer, an else and any other
// operator fall outside it.
func firstMatchBody(loop *ast.ForStmt) (firstMatchShape, bool) {
	if loop == nil {
		return firstMatchShape{}, false
	}
	guard, branch, match, ok := guardBody(loop.Body)
	if !ok {
		return firstMatchShape{}, false
	}
	condition, ok := guard.Cond.(*ast.BinaryExpr)
	if !ok {
		return firstMatchShape{}, false
	}
	// The continue is what separates the two forms, and each admits exactly one
	// operator: == with the match inside the if, != with the bare continue and the
	// match after it.
	want := token.NEQ
	if branch == nil {
		want = token.EQL
	}
	if condition.Op != want {
		return firstMatchShape{}, false
	}
	return firstMatchShape{loop: loop, guard: guard, match: match, op: condition.Op, branch: branch}, true
}

// guardBody is the structural decision the two first-match forms and the byte set
// range share: a loop body of one if with no initializer and no else, whose body is
// either exactly one return of one result or exactly one bare unlabeled continue with
// a return of one result immediately after it.
//
// It returns the guard, the bare continue when the body holds one and nil for the
// equality form, and the return that follows the guard or sits inside it. It decides
// that structure and nothing else: each caller keeps its own operator, operand and
// object checks, which is what keeps the keyed, indexed and byte set scans exactly as
// narrow as they were.
func guardBody(body *ast.BlockStmt) (*ast.IfStmt, *ast.BranchStmt, *ast.ReturnStmt, bool) {
	if body == nil || len(body.List) < 1 || len(body.List) > 2 {
		return nil, nil, nil, false
	}
	guard, ok := body.List[0].(*ast.IfStmt)
	if !ok || guard.Init != nil || guard.Else != nil || guard.Body == nil ||
		len(guard.Body.List) != 1 {
		return nil, nil, nil, false
	}
	if len(body.List) == 1 {
		match, ok := guard.Body.List[0].(*ast.ReturnStmt)
		if !ok || len(match.Results) != 1 {
			return nil, nil, nil, false
		}
		return guard, nil, match, true
	}
	branch, ok := guard.Body.List[0].(*ast.BranchStmt)
	if !ok || branch.Tok != token.CONTINUE || branch.Label != nil {
		return nil, nil, nil, false
	}
	match, ok := body.List[1].(*ast.ReturnStmt)
	if !ok || len(match.Results) != 1 {
		return nil, nil, nil, false
	}
	return guard, branch, match, true
}

// indexFirstMatch builds the conditional statement counts of one proved indexed
// scan and indexes them under each of the scan's statement nodes, so the results
// for exactly those nodes carry them and no other node does. The skip form adds a
// fourth node for its bare continue. The work links the pair itself, which is what
// lets the package scoping restate the pair's assumptions while the counts still
// read them. A declaration whose narrower shape was never recorded indexes nothing.
func (a *analyzer) indexFirstMatch(declaration ast.Node, cases *SearchCases) {
	decl, ok := declaration.(*ast.FuncDecl)
	if !ok || cases == nil {
		return
	}
	shape, ok := a.scanShapes[decl]
	if !ok {
		return
	}
	if a.firstMatch == nil {
		a.firstMatch = map[ast.Node]*FirstMatchWork{}
	}
	symbol := cases.Size.Symbol
	upper := BigO.String() + "(" + symbol + ")"
	perEntry := "0 if " + symbol + " = 0, otherwise 1 to " + symbol
	works := []*FirstMatchWork{
		{
			Size:        cases.Size,
			Certainty:   cases.Certainty,
			Iterations:  perEntry,
			Evaluations: "1 to " + symbol + " + 1",
			cases:       cases,
			statement:   shape.loop,
			shape:       shape,
		},
		{
			Size:           cases.Size,
			Certainty:      cases.Certainty,
			Evaluations:    perEntry,
			CumulativeTime: upper,
			cases:          cases,
			statement:      shape.guard,
			shape:          shape,
		},
	}
	// The skip form adds the bare continue between the guard and the match return:
	// it runs once for every entry that does not match, so its executions reach the
	// size and its cumulative work carries the same linear bound the guard does.
	if shape.branch != nil {
		works = append(works, &FirstMatchWork{
			Size:           cases.Size,
			Certainty:      cases.Certainty,
			Executions:     "0 to " + symbol,
			CumulativeTime: upper,
			cases:          cases,
			statement:      shape.branch,
			shape:          shape,
		})
	}
	works = append(works, &FirstMatchWork{
		Size:           cases.Size,
		Certainty:      cases.Certainty,
		Executions:     "0 if " + symbol + " = 0, otherwise 0 or 1",
		CumulativeTime: BigO.String() + "(" + searchUnit + ")",
		cases:          cases,
		statement:      shape.match,
		shape:          shape,
	})
	for _, work := range works {
		a.firstMatch[work.statement] = work
	}
}

// searchHeader checks the indexed scan's own header by object identity and
// reports the fresh index. The shared header and length checks do the work, and
// the guard cost check admits the one precondition a len over a string states
// under its own name.
func (a *analyzer) searchHeader(loop *ast.ForStmt, values *types.Var) (*types.Var, bool) {
	index, bound, ok := a.strictLoopHeader(loop)
	if !ok || !a.indexedLengthGuard(bound, values) || !searchGuardCost(a.classifyExpr(loop.Cond), values) {
		return nil, false
	}
	return index, true
}

// searchGuardCost reports whether one indexed guard costs a constant. The shared
// guard check proves that shape and admits the precondition a len over a slice
// states. A len over a string states the same precondition under the name of
// len, which is admitted here and only for a string parameter, so no other rule
// reads it.
func searchGuardCost(class classification, values *types.Var) bool {
	if constantGuardCost(class) {
		return true
	}
	bound := class.bound
	return types.Unalias(values.Type()) == types.Typ[types.String] && constantCost(bound) &&
		bound.Certainty == CertaintyConditional && len(bound.Assumptions) == 1 &&
		isLenNamedShadowAssumption(bound.Assumptions[0])
}

// Require distinct parameters with the expected spelling and resolved
// types. Each use must refer to the corresponding parameter object.
func (a *analyzer) searchParameters(declaration *ast.FuncDecl) (*types.Var, *types.Var, bool) {
	fields := declaration.Type.Params.List
	if len(fields) != 2 || !a.plainIntSlice(fields[0].Type) || !a.isPlainInt(fields[1].Type) {
		return nil, nil, false
	}
	values, ok := a.searchParameter(fields[0])
	if !ok {
		return nil, nil, false
	}
	target, ok := a.searchParameter(fields[1])
	if !ok || target == values {
		return nil, nil, false
	}
	return values, target, true
}

// searchScanShape reports the two parameter objects of an indexed scan and
// the strategy its pair demands. The int pair is the original scan; a byte
// pair reads one byte at a time from a []byte or a string.
func (a *analyzer) searchScanShape(declaration *ast.FuncDecl) (*types.Var, *types.Var, SearchStrategy, bool) {
	if values, target, ok := a.searchParameters(declaration); ok {
		return values, target, SearchScan, true
	}
	if data, key, ok := a.byteScanParameters(declaration); ok {
		return data, key, SearchByteScan, true
	}
	return nil, nil, SearchScan, false
}

// byteScanParameters matches the two parameter fields of a byte scan:
// (data []byte, key byte) or (text string, key byte). Each field declares
// one name, both types are spelled plainly, and the key is the predeclared
// byte.
func (a *analyzer) byteScanParameters(declaration *ast.FuncDecl) (*types.Var, *types.Var, bool) {
	return a.byteKeyParameters(declaration, true)
}

// byteRangeParameters matches the (data []byte, key byte) pair of a byte
// range. Only a slice qualifies: a range over a string decodes runes, and
// its single-index form visits only rune starts, so a (string, byte) range
// can skip bytes inside a rune.
func (a *analyzer) byteRangeParameters(declaration *ast.FuncDecl) (*types.Var, *types.Var, bool) {
	return a.byteKeyParameters(declaration, false)
}

// byteKeyParameters matches the two parameter fields a byte search shares: a
// byte input and the predeclared byte key, each one plainly spelled under one
// name. The string input is admitted only when allowString is set.
func (a *analyzer) byteKeyParameters(declaration *ast.FuncDecl, allowString bool) (*types.Var, *types.Var, bool) {
	fields := declaration.Type.Params.List
	if len(fields) != 2 || !a.isPlainByte(fields[1].Type) {
		return nil, nil, false
	}
	if !a.isPlainByteSlice(fields[0].Type) &&
		(!allowString || !a.isPredeclared(fields[0].Type, types.Typ[types.String])) {
		return nil, nil, false
	}
	data, ok := a.searchParameter(fields[0])
	// A blank name declares no parameter for the size to cite.
	if !ok || data.Name() == "_" {
		return nil, nil, false
	}
	key, ok := a.searchParameter(fields[1])
	if !ok || key == data {
		return nil, nil, false
	}
	return data, key, true
}

// The spelling alone would also accept a local alias called byte. Byte is
// the predeclared alias of uint8, so its object is looked up by its literal
// name in the universe, which also refuses a same-package declaration
// substituting the name.
func (a *analyzer) isPlainByte(expr ast.Expr) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == "byte" && a.evidence.object(ident) == types.Universe.Lookup("byte")
}

// isPlainByteSlice requires both the []byte syntax and a resolved slice of
// the predeclared byte. The checker gives byte a basic type of its own,
// distinct from the uint8 basic it aliases, so the element is compared
// against the universe's byte object rather than types.Typ[types.Uint8].
func (a *analyzer) isPlainByteSlice(expr ast.Expr) bool {
	slice, ok := expr.(*ast.ArrayType)
	if !ok || slice.Len != nil || !a.isPlainByte(slice.Elt) {
		return false
	}
	resolved, ok := types.Unalias(a.evidence.typeOf(expr)).(*types.Slice)
	return ok && types.Unalias(resolved.Elem()) == types.Universe.Lookup("byte").Type()
}

// Look up the definition, so assignments to existing storage cannot
// pass as fresh locals. Unaliasing preserves distinct named types.
func (a *analyzer) freshIntegerLocal(expr ast.Expr, kind types.BasicKind) (*types.Var, bool) {
	ident, ok := expr.(*ast.Ident)
	if !ok {
		return nil, false
	}
	variable, ok := a.evidence.defs[ident].(*types.Var)
	if !ok || variable == nil {
		return nil, false
	}
	basic, ok := types.Unalias(variable.Type()).(*types.Basic)
	return variable, ok && basic.Kind() == kind
}

// searchParameter returns the one parameter object a field declares.
func (a *analyzer) searchParameter(field *ast.Field) (*types.Var, bool) {
	if len(field.Names) != 1 {
		return nil, false
	}
	variable, ok := a.evidence.defs[field.Names[0]].(*types.Var)
	return variable, ok && variable != nil
}

// The index form returns exactly -1 on a miss.
func searchReturnsMissing(statement ast.Stmt) bool {
	returnStatement, ok := statement.(*ast.ReturnStmt)
	if !ok || len(returnStatement.Results) != 1 {
		return false
	}
	return isMinusOne(returnStatement.Results[0])
}

// Go parses -1 as unary minus applied to the integer literal 1.
// Check both tokens to exclude other expressions with the same value.
func isMinusOne(expr ast.Expr) bool {
	unary, ok := expr.(*ast.UnaryExpr)
	return ok && unary.Op == token.SUB && isIntegerLiteral(unary.X, searchUnit)
}

// A match returns the loop index, the predeclared true or the predeclared
// false, checked against the supplied operator. Callers identify the operands.
// No skip form is admitted.
func (a *analyzer) firstMatchGuard(body *ast.BlockStmt, want types.Object, op token.Token) (*ast.BinaryExpr, bool) {
	return a.firstMatchShape(body, want, op, false)
}

// Sequential searches may return on equality or skip a mismatch with continue.
func (a *analyzer) firstMatchOrSkip(body *ast.BlockStmt, want types.Object) (*ast.BinaryExpr, bool) {
	return a.firstMatchShape(body, want, token.EQL, true)
}

// The structural decision is the shared guardBody one: a plain if with one
// statement, no initializer and no else, whose body returns want or holds the bare
// continue with the return of want after it.
//
// The one-statement body returns want when the condition tests op. The
// two-statement body admits the skip form only when allowSkip is set: its
// condition then tests the opposite of op.
func (a *analyzer) firstMatchShape(body *ast.BlockStmt, want types.Object, op token.Token, allowSkip bool) (*ast.BinaryExpr, bool) {
	guard, branch, match, ok := guardBody(body)
	if !ok || (branch != nil && !allowSkip) {
		return nil, false
	}
	if branch != nil {
		if op == token.EQL {
			op = token.NEQ
		} else {
			op = token.EQL
		}
	}
	if !a.objectIs(match.Results[0], want) {
		return nil, false
	}
	condition, ok := guard.Cond.(*ast.BinaryExpr)
	if !ok || condition.Op != op {
		return nil, false
	}
	return condition, true
}

// Compare objects because a declaration can shadow true or false.
func (a *analyzer) objectIs(expr ast.Expr, want types.Object) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && a.evidence.object(ident) == want
}

// The indexed scan must read the same index the match compares against the
// target, and the match must hand back the object the caller settled on.
func (a *analyzer) searchGuard(body *ast.BlockStmt, values, target, index *types.Var, match types.Object) bool {
	condition, ok := a.firstMatchOrSkip(body, match)
	if !ok {
		return false
	}
	operand, ok := a.nonKeyOperand(condition, target)
	return ok && a.indexedTerm(operand, values, index)
}

// nonKeyOperand requires exactly one use of the key parameter as an operand.
// The caller checks the other expression against the range variable or indexed read.
func (a *analyzer) nonKeyOperand(condition *ast.BinaryExpr, key *types.Var) (ast.Expr, bool) {
	switch {
	case a.objectOf(condition.X) == key && a.objectOf(condition.Y) != key:
		return condition.Y, true
	case a.objectOf(condition.Y) == key && a.objectOf(condition.X) != key:
		return condition.X, true
	}
	return nil, false
}

// searchScanCases builds the pair of one indexed scan. The size counts the
// elements of an int slice or the bytes of a byte input, and the evidence names
// what each step reads and what the two worst paths hand back.
func searchScanCases(values *types.Var, strategy SearchStrategy, fromString, byIndex bool, symbol string) SearchCases {
	unit := scanUnitFor(strategy, byIndex, fromString)
	size := searchDimension(values, symbol)
	if strategy == SearchByteScan {
		size = byteLengthDimension(values, symbol)
	}
	return searchCasesPair(strategy, size,
		SearchCase{Evidence: searchBestEvidence(unit.label), Reason: searchBestReason(unit.label)},
		SearchCase{Growth: GrowthLinear, Expression: linearExpression(symbol),
			Evidence: unit.worst(symbol), Reason: searchWorstReason()})
}

func searchCasesPair(strategy SearchStrategy, size Dimension, best, worst SearchCase) SearchCases {
	best.Case, best.Kind, best.Growth, best.Expression = searchBest, Theta, GrowthConstant, "1"
	worst.Case, worst.Kind = searchWorst, Theta
	pair := SearchCases{Strategy: strategy, Scope: searchScope, Size: size, Best: best, Worst: worst}
	if strategy.readsDescriptorDirectly() {
		pair.Certainty = CertaintyEstablished
	} else {
		pair.Certainty = CertaintyConditional
		pair.Assumptions = []string{searchAssumption}
	}
	return pair
}

// Measure the slice length at entry using the chosen symbol.
func searchDimension(values *types.Var, symbol string) Dimension {
	name := values.Name()
	return Dimension{Name: name, Symbol: symbol, Definition: symbol + " = len(" + name + ")"}
}

// scanUnit describes the input size, comparison and return values in the evidence.
type scanUnit struct {
	label string
	step  string
	whole string
	hit   string
	miss  string
	note  string
}

// scanUnitFor names the wording of one indexed scan from its parameter pair, its
// result shape and whether its parameter is a string.
func scanUnitFor(strategy SearchStrategy, byIndex, fromString bool) scanUnit {
	hit, miss := "returns its index", "returns -1"
	if !byIndex {
		hit, miss = "returns true", "returns false"
	}
	if strategy != SearchByteScan {
		return scanUnit{label: "slice", step: "comparisons", whole: "elements", hit: hit, miss: miss}
	}
	unit := scanUnit{label: "input", step: "byte comparisons", whole: "bytes", hit: hit, miss: miss}
	if fromString {
		unit.note = "a position can be a UTF-8 continuation byte, and invalid UTF-8 is read as plain bytes"
	}
	return unit
}

// worst names what the scan reads and what the two worst paths hand back.
func (u scanUnit) worst(symbol string) []string {
	evidence := []string{
		"the index starts at " + searchStart + " and increases by one up to " + symbol + " without overflowing",
		"a nonempty " + u.label + " needs 1 to " + symbol + " " + u.step + ", each with constant work",
	}
	if u.note != "" {
		evidence = append(evidence, u.note)
	}
	evidence = append(evidence,
		"a first match at the last position "+u.hit+" from inside the loop",
		"only an absent target reaches the failed guard and "+u.miss)
	return append(evidence,
		"both paths compare all "+symbol+" "+u.whole+", making the linear bound tight",
		"the initial guard still runs on an empty "+u.label)
}

// searchBestEvidence names the guard every call evaluates and the tight constant
// bound, over an input of one label.
func searchBestEvidence(label string) []string {
	return []string{
		"every call evaluates the initial loop guard, even for an empty " + label,
		"a match at the front needs just one fixed-width comparison, making the constant bound tight",
	}
}

// The renderer supplies the bound beside the reason.
func searchBestReason(label string) string {
	return "a match at the front ends the scan after one comparison, and an empty " + label +
		" performs no comparison at all"
}

func searchWorstReason() string {
	return "a last-position match or a miss requires a full scan"
}
