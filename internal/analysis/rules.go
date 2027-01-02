package analysis

import (
	"fmt"
	"go/ast"
	gobconstant "go/constant"
	"go/token"
	"go/types"
	"slices"
	"strings"
)

// classification is the outcome of applying the rules to one target: either a
// supported bound with its evidence, or an unknown with the specific reason.
//
// A classification always carries a reason. There is no path that produces an
// empty one, so a result can never claim support without saying what supports
// it, or admit ignorance without saying what it is ignorant of.
//
// Whether a classification is supported is decided by its bound, never by its
// reason: a supported result carries a reason too, so testing the reason for
// emptiness would read a justified constant as an unsupported one.
type classification struct {
	// bound is the supported bound, or the zero Bound when the target is not
	// supported.
	bound Bound
	// reason explains the outcome, and is never empty.
	reason string
	// cause is the short root reason an enclosing operation reports in place of
	// this classification's whole reason. Propagating the cause and not the
	// reason is what keeps a deep expression from producing a reason as long as
	// the expression: each level contributes its own framing and inherits the
	// cause it was given, so no chain of parents concatenates the whole subtree.
	cause string
	// assumptions are preconditions the bound depends on that this file cannot
	// verify. Non-empty forces CertaintyConditional.
	assumptions []string
	// trips is the exact number of body entries of a recognized range statement,
	// or nil for every target the rules do not count. It rides along with the
	// classification and is never composed into a bound.
	trips *Trips
	// cumulative is the work one operation of a proved loop performs over one entry
	// into that loop, or nil for every operation the rules do not place inside one.
	// The target is a direct statement of a proved range body, or, on the proved
	// halving shape, the body's assignment or the loop's own condition expression.
	// The rules that establish it run where the loop's time is proved, not here, so
	// this is filled in by the caller that holds the node and its loop together.
	cumulative *Cumulative
	// halving is the pair of exact counts one recognized halving loop performs per
	// entry into it, or nil for every loop the rules do not recognize. Like Trips
	// it rides along with the classification and is never composed into a bound.
	halving *Halving
	// nested is the pair of exact frequencies one recognized pair of nested range
	// loops states, or nil for every statement the rules do not recognize. It
	// belongs to the outer range statement alone, and like Trips it is never
	// composed into a bound. The pair's own bound rides in bound above, established
	// by its own proof and never read out of these frequencies.
	nested *NestedRanges
	// indexed is the set of exact counts one recognized pair of indexed loops states,
	// or nil for every statement the rules do not recognize. It belongs to the outer
	// loop statement alone. Unlike Trips it is conditional, so it carries the
	// assumptions its lengths rest on, and like Trips it is never composed into a bound.
	indexed *IndexedPair
	// triangular is the set of exact dependent counts one recognized pair of indexed
	// loops states, or nil for every statement the rules do not recognize. It belongs
	// to the outer loop statement alone, and like Indexed it is conditional, so it
	// carries the assumptions its size rests on and is never composed into a bound.
	triangular *Triangular
	// search holds case bounds for the declaration only. They cannot
	// replace the unknown time of an arbitrary invocation.
	search *SearchCases
	// amortized is one justified amortized time bound over one named sequence of
	// operations, or nil for every target the rules prove no such bound about. It
	// belongs to the inner loop statement alone, rides beside an unknown
	// per-execution bound that is never replaced by the average, and is never
	// composed into anything.
	amortized *Amortized
	// Only a verified pair-counting declaration carries optional advice.
	optimization *Optimization
	// space is the logical storage one declaration sets aside per invocation, or nil
	// when the storage rules prove nothing. It is proved independently of the bound
	// above, so a constant cost never stands for a constant storage.
	space *Space
	// sizes are the independent input sizes one growing bound states, in the order the
	// bound renders them: one term for a bound that grows in a single size and two for
	// one the rules proved over two of them. Every other target carries none — a
	// constant, an unsupported target and every growth class whose sizes are not
	// independent lengths a sum may add — so a composition reads size identity off
	// these terms and never off a rendered symbol or definition.
	sizes []scanSize
}

// supported reports whether the classification carries a supported bound.
func (c classification) supported() bool { return c.bound.Supported() }

// failed reports whether the classification is unsupported.
func (c classification) failed() bool { return !c.supported() }

// halvingSupported reports whether the classification is the proved logarithmic bound
// of a recognized halving loop: the typed growth class and the counts the same proof
// established, both present. A consumer deciding what a loop may be composed into
// reads this and never its reason.
func (c classification) halvingSupported() bool {
	return c.supported() && c.bound.Growth == GrowthLogarithmic && c.halving != nil
}

// growing reports whether a classification carries a supported bound that grows
// with an input size.
//
// Such a bound is not a constant, so no rule that sums its children into a constant
// may accept one. The test is on the typed growth class and never on the rendered
// expression, so a bound that merely looks like a constant cannot slip through it.
func (c classification) growing() bool {
	return c.bound.Supported() && c.bound.Growth != GrowthConstant
}

// growingCause is the root cause an enclosing operation reports in place of a child
// whose bound grows with an input size and names none of its own.
const growingCause = "a supported part of it has an inclusive cost that grows with an input size"

// constantPerExecution reports whether a classification carries the one shape of
// child result a composition of constant work may accept: an established Θ(1) bound
// with real evidence and no assumption.
//
// Every half matters. An unsupported or unevidenced bound names nothing behind it,
// an assumption is a precondition the file could not settle, and a bound that grows
// is not a constant however it renders. The expression is checked against the growth
// class only to refuse a bound whose own halves disagree.
func constantPerExecution(class classification) bool {
	bound := class.bound
	if !bound.Supported() || bound.Growth != GrowthConstant || bound.Expression != "1" {
		return false
	}
	if bound.Certainty != CertaintyEstablished || len(bound.Assumptions) > 0 {
		return false
	}
	return hasEvidence(bound.Evidence)
}

// constantPerEvaluation accepts a conditional cost only when promote can
// carry every reported assumption into the enclosing expression.
func constantPerEvaluation(class classification) bool {
	if !constantCost(class.bound) {
		return false
	}
	if class.bound.Certainty == CertaintyEstablished {
		return len(class.assumptions) == 0 && len(class.bound.Assumptions) == 0
	}
	return class.bound.Certainty == CertaintyConditional && len(class.assumptions) > 0 &&
		slices.Equal(class.bound.Assumptions, statedAssumptions(class.assumptions))
}

// hasEvidence reports whether every entry of an evidence list names a rule: the list
// is non-empty and no entry is empty or blank whitespace. An evidence list whose
// entries are all blank names nothing that supports the bound it is attached to.
func hasEvidence(evidence []string) bool {
	if len(evidence) == 0 {
		return false
	}
	for _, entry := range evidence {
		if strings.TrimSpace(entry) == "" {
			return false
		}
	}
	return true
}

// causeSet retains the first two distinct reasons. Once full, it counts
// each additional part whose reason is absent from the retained list.
type causeSet struct {
	list    []string
	omitted int
}

const maxCauses = 2

// A supported but growing child also prevents a constant-time proof.
func (c *causeSet) add(child classification) {
	if child.failed() {
		c.addCause(child.cause)
		return
	}
	if child.growing() {
		cause := child.cause
		if cause == "" {
			cause = growingCause
		}
		c.addCause(cause)
	}
}

// addCause records one root cause, keeping the first few distinct ones.
func (c *causeSet) addCause(cause string) {
	if cause == "" {
		return
	}
	for _, seen := range c.list {
		if seen == cause {
			return
		}
	}
	if len(c.list) == maxCauses {
		c.omitted++
		return
	}
	c.list = append(c.list, cause)
}

// text renders the collected causes.
func (c causeSet) text() string {
	text := strings.Join(c.list, "; ")
	switch c.omitted {
	case 0:
		return text
	case 1:
		return text + "; and 1 more unsupported part"
	default:
		return text + fmt.Sprintf("; and %d more unsupported parts", c.omitted)
	}
}

// promote builds the classification of an operation every part of which is
// supported, carrying their assumptions up.
//
// A parent may never claim more certainty than the least certain thing it is made
// of. An operation over one conditional operand and one established operand is
// conditional, because its cost includes evaluating the conditional one: reporting
// the parent as established would drop a precondition the parent depends on, and
// the reader would have to know to look at the child to find it.
//
// The same rule closes the parent off from a child that grows. An operation is
// constant only when every part of it is, so one part whose bound grows with an
// input size makes the parent assert nothing rather than collapse that growth into
// a constant. The guard is here and not only at the callers because the callers are
// exactly the places that decide a whole operation is supported.
func promote(evidence []string, reason string, children ...classification) classification {
	var failed causeSet
	for _, child := range children {
		failed.add(child)
	}
	if cause := failed.text(); cause != "" {
		return unsupported("the operation is not a supported constant-time operation", cause)
	}
	var assumptions []string
	for _, child := range children {
		assumptions = appendAssumptions(assumptions, child.assumptions...)
	}
	if len(assumptions) > 0 {
		return conditionalConstant(evidence, assumptions, reason)
	}
	return constant(evidence, reason)
}

// appendAssumptions adds the assumptions not already listed, so a list stays
// short and free of duplicates however many children carry the same one.
func appendAssumptions(list []string, more ...string) []string {
	for _, value := range more {
		if value == "" {
			continue
		}
		found := false
		for _, seen := range list {
			if seen == value {
				found = true
				break
			}
		}
		if !found {
			list = append(list, value)
		}
	}
	return list
}

// constant builds a supported constant bound from its evidence.
func constant(evidence []string, reason string) classification {
	return classification{
		bound: Bound{
			Kind:       Theta,
			Expression: "1",
			Growth:     GrowthConstant,
			Certainty:  CertaintyEstablished,
			Evidence:   evidence,
		},
		reason: reason,
	}
}

// conditionalConstant is a constant bound that holds only if the listed
// preconditions hold.
func conditionalConstant(evidence []string, assumptions []string, reason string) classification {
	return classification{
		bound: Bound{
			Kind:        Theta,
			Expression:  "1",
			Growth:      GrowthConstant,
			Certainty:   CertaintyConditional,
			Evidence:    evidence,
			Assumptions: statedAssumptions(assumptions),
		},
		reason:      reason,
		assumptions: assumptions,
	}
}

// Preserve the original wording for slice length alone. Name len when
// cap, nil, min or max also appears. Keep first-use order and leave the
// assumption keys used for composition unchanged.
func statedAssumptions(assumptions []string) []string {
	if !slices.Contains(assumptions, lenNamedShadowAssumption) &&
		!slices.Contains(assumptions, capShadowAssumption) &&
		!slices.Contains(assumptions, nilShadowAssumption) &&
		!slices.Contains(assumptions, minShadowAssumption) &&
		!slices.Contains(assumptions, maxShadowAssumption) {
		return assumptions
	}
	stated := []string(nil)
	for _, assumption := range assumptions {
		if assumption == lenShadowAssumption {
			assumption = lenNamedShadowAssumption
		}
		stated = appendAssumptions(stated, assumption)
	}
	return stated
}

// linear builds the inclusive Θ(1 + symbol) bound of one target whose cost is one
// fixed setup plus one Θ(1) unit for every entry the size counts.
//
// The setup is kept in the expression instead of being simplified away, so the bound
// is also true of a zero-length input: at zero it costs Θ(1) and not nothing.
func linear(evidence []string, dimension Dimension, reason string) classification {
	return classification{
		bound: Bound{
			Kind:       Theta,
			Expression: linearExpression(dimension.Symbol),
			Growth:     GrowthLinear,
			Dimension:  dimension,
			Certainty:  CertaintyEstablished,
			Evidence:   evidence,
		},
		reason: reason,
	}
}

// linearExpression renders the bounded function of a bound that grows in one input
// size: the setup, then the symbol the size is written in.
func linearExpression(symbol string) string { return "1 + " + symbol }

// logarithmic includes constant work at the base case or final loop guard.
func logarithmic(evidence []string, dimension Dimension, reason string) classification {
	return classification{
		bound: Bound{
			Kind:       Theta,
			Expression: logarithmicExpression(dimension.Symbol),
			Growth:     GrowthLogarithmic,
			Dimension:  dimension,
			Certainty:  CertaintyEstablished,
			Evidence:   evidence,
		},
		reason: reason,
	}
}

// nestedRanges preserves both typed dimensions on a proved nested bound.
func nestedRanges(evidence []string, outer, inner Dimension, reason string) classification {
	return classification{
		bound: Bound{
			Kind:           Theta,
			Expression:     NestedExpression(outer.Symbol, inner.Symbol),
			Growth:         GrowthNestedRanges,
			Dimension:      outer,
			InnerDimension: inner,
			Certainty:      CertaintyEstablished,
			Evidence:       evidence,
		},
		reason: reason,
	}
}

// sequentialRanges preserves both proved traversals' dimensions on one additive
// bound, the first size on Dimension and the second on InnerDimension, in loop order.
func sequentialRanges(evidence []string, first, second Dimension, reason string) classification {
	return classification{
		bound: Bound{
			Kind:           Theta,
			Expression:     SequentialExpression(first.Symbol, second.Symbol),
			Growth:         GrowthSequentialRanges,
			Dimension:      first,
			InnerDimension: second,
			Certainty:      CertaintyEstablished,
			Evidence:       evidence,
		},
		reason: reason,
	}
}

// nestedCause is the root cause an enclosing operation reports in place of a nested
// pair's whole reason, once its inclusive cost is proved.
const nestedCause = "the inclusive cost of a pair of nested slice ranges grows in both lengths"

// logarithmicCause is the root cause an enclosing operation reports in place of a
// halving loop's whole reason, once its inclusive cost is proved.
const logarithmicCause = "the inclusive cost of a halving loop grows logarithmically with the integer " +
	"parameter it halves"

// unknown builds an unsupported classification whose reason is also its root
// cause: this is the shape of a rule that stopped at something it could not
// account for, with nothing below it to blame.
func unknown(reason string) classification {
	return classification{reason: reason, cause: reason}
}

// unsupported builds an unsupported classification that frames a child's root
// cause rather than repeating the child's whole explanation.
func unsupported(framing string, cause string) classification {
	return classification{reason: framing + ": " + cause, cause: cause}
}

// classifyStatement classifies one executable statement per execution,
// memoized per node.
//
// The memo exists because a body is reached twice: once when the traversal
// records the statement's own result, and once when its enclosing declaration or
// closure composes its bound. Classifying once and reusing the outcome keeps the
// analysis to a single evaluation of every node.
func (a *analyzer) classifyStatement(stmt ast.Stmt) classification {
	if cached, ok := a.statements[stmt]; ok {
		return cached
	}
	classified := a.classifyStatementOnce(stmt)
	a.statements[stmt] = classified
	return classified
}

// classifyStatementOnce applies the rules to one statement.
//
// Every statement gets a result: a supported bound where the rules cover it, and
// a specific unsupported reason otherwise. A statement inside a construct the
// rules do not support is still classified per execution, because the question
// "what does this statement cost when it runs" is independent of "how many times
// does the enclosing construct run it".
func (a *analyzer) classifyStatementOnce(stmt ast.Stmt) classification {
	switch node := stmt.(type) {
	case *ast.AssignStmt:
		return a.classifyAssign(node)
	case *ast.IncDecStmt:
		return a.classifyIncDec(node)
	case *ast.ReturnStmt:
		return a.classifyReturn(node)
	case *ast.ExprStmt:
		return a.classifyExpr(node.X)
	case *ast.DeclStmt:
		return a.classifyDecl(node)
	case *ast.IfStmt:
		// A whole-function or loop rule can still bound both paths.
		return unknown("GoBigO combines branch costs only when it recognizes the surrounding function or loop")
	case *ast.RangeStmt:
		return a.classifyRange(node)
	case *ast.ForStmt:
		return a.classifyFor(node)
	case *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
		return unknown("branching constructs are not supported; which branch runs depends on values this " +
			"analysis does not evaluate")
	case *ast.LabeledStmt:
		return unknown("a labeled statement is not classified; control transfer through a label is not " +
			"analyzed")
	case *ast.GoStmt:
		return unknown("a go statement starts a concurrent execution whose scheduling and synchronization " +
			"cost the cost model does not cover")
	case *ast.DeferStmt:
		return unknown("a defer statement's cost depends on when the deferred call runs, which is not part " +
			"of this statement's execution")
	default:
		return unknown(unsupportedStatement(stmt))
	}
}

// classifyAssign classifies a simple assignment or short variable declaration.
//
// The rule is narrow on purpose. An assignment is constant only when every
// right-hand side is a supported scalar operation and every destination is
// storage the rules can account for. Assigning a slice header, a map entry, a
// channel, a function, an interface, or an array is reported unknown: the rules
// justify no bound for copying those. An array is excluded as an aggregate the
// rules do not cover, not as storage of an unfixed size: its type fixes its size.
// The result type of the expression is never the sole basis for the claim.
//
// The cost of the whole is the shared straight-line sum of its parts, so one
// right-hand side whose own cost grows states that growth here rather than
// losing it: the assignment evaluates each right-hand side once, stores each
// destination once and performs nothing else.
func (a *analyzer) classifyAssign(assign *ast.AssignStmt) classification {
	if assign.Tok == token.DEFINE {
		return a.classifyDefine(assign)
	}

	var children []classification
	for _, rhs := range assign.Rhs {
		children = append(children, a.classifyExpr(rhs))
	}
	for _, lhs := range assign.Lhs {
		children = append(children, a.destination(lhs))
	}
	return a.composeStraightLine(
		assign,
		"assignment",
		"simple assignment of supported scalar values",
		[]string{
			"every right-hand side is a supported fixed-width scalar operation",
			"every destination is storage of a fixed width",
		},
		"the assignment evaluates every right-hand side once and stores every destination once, and performs "+
			"no other operation, so the right-hand sides carry the whole of its cost",
		children...,
	)
}

// classifyDefine classifies a short variable declaration (:=).
//
// A declaration both evaluates its initializers and stores into fresh storage, so
// both halves are accounted for. A declaration whose initializer copies an
// aggregate — a slice literal with elements, a map, a struct, an array — is
// reported unknown: building the literal is the work, and the rules justify no
// bound for the copy. That the stored type is cheap to name — a "slice header",
// say — settles nothing.
//
// The initializer's own cost is charged here and here alone, through the shared
// straight-line sum, so a declaration whose initializer calls a proved scan
// states that scan's bound once and a later read of the new local stays the
// constant read it is.
func (a *analyzer) classifyDefine(define *ast.AssignStmt) classification {
	var children []classification
	for _, lhs := range define.Lhs {
		children = append(children, a.destination(lhs))
	}
	for _, rhs := range define.Rhs {
		children = append(children, a.classifyExpr(rhs))
	}
	return a.composeStraightLine(
		define,
		"short variable declaration",
		"short declaration of supported scalar values",
		[]string{"every initializer is a supported fixed-width scalar operation"},
		"the declaration evaluates every initializer once and stores every destination once into fresh "+
			"storage, and performs no other operation, so the initializers carry the whole of its cost",
		children...,
	)
}

// classifyIncDec classifies x++ and x--.
//
// The operand must be storage the rules can account for and a fixed-width scalar.
// An increment of a map entry, of an element reached through work this analysis
// cannot classify, or of a value whose type is unknown is not classified: the rule
// depends on the operand's width, and an unresolved operand has none.
func (a *analyzer) classifyIncDec(incdec *ast.IncDecStmt) classification {
	operand := a.destination(incdec.X)
	if operand.failed() {
		return unsupported(fmt.Sprintf("%s does not operate on supported fixed-width scalar storage",
			incdec.Tok), operand.cause)
	}
	return promote(
		[]string{"increment or decrement of a resolved fixed-width scalar operand"},
		fmt.Sprintf("%s updates one fixed-width scalar value", incdec.Tok),
		operand,
	)
}

// classifyReturn classifies a return statement.
//
// The general return rule requires fixed-width scalar expressions and
// result types. A verified direct return of a reference or descriptor
// already has a statement result from composeValueReturn. No other
// return inherits that proof.
//
// A returned expression's own cost is charged here through the shared
// straight-line sum, so handing back the result of a proved scan states that
// scan's bound rather than dropping it, and the hand-off itself stays constant.
func (a *analyzer) classifyReturn(returnStmt *ast.ReturnStmt) classification {
	haveResults := len(returnStmt.Results) > 0
	var children []classification
	for _, result := range returnStmt.Results {
		children = append(children, a.classifyExpr(result))
	}
	if cause := unsupportedParts(children...); cause != "" {
		return unsupported("return is not a supported constant-time operation", cause)
	}
	if signature := a.checkResultTypes(returnStmt, haveResults); signature.failed() {
		return signature
	}
	if !haveResults {
		return constant([]string{"return with no result expressions"}, "bare return transfers control")
	}
	return a.composeStraightLine(
		returnStmt,
		"return",
		"return of supported scalar values",
		[]string{"every returned expression is a supported fixed-width scalar operation"},
		"the return evaluates every result expression once and hands the values back, and performs no "+
			"other operation, so the result expressions carry the whole of its cost",
		children...,
	)
}

// unsupportedParts collects the causes of the parts of one operation the rules
// did not prove, and reports none when every part carries a supported bound. A
// part that grows is not a gap, so it is not collected here: the caller decides
// whether the sum of its parts states a bound.
func unsupportedParts(parts ...classification) string {
	var failed causeSet
	for _, part := range parts {
		if part.failed() {
			failed.addCause(part.cause)
		}
	}
	return failed.text()
}

// checkResultTypes reports whether every declared result of the function a
// return belongs to is a fixed-width scalar.
//
// The enclosing declaration or function literal is what a return hands its value
// to, so the result signature is part of the return's own cost, and a signature
// the checker cannot resolve is not trusted. A function with no declared
// results accepts a bare return and nothing else.
func (a *analyzer) checkResultTypes(stmt ast.Stmt, haveResults bool) classification {
	fields, ok := a.enclosingResults(stmt)
	if !ok {
		return unknown("the returned value is not inside a function this analysis can read")
	}
	if fields == nil {
		if haveResults {
			return unknown("the enclosing function declares no result type, so what the return hands back " +
				"is not established")
		}
		return constant([]string{"the enclosing function declares no result"}, "the function has no result to hand back")
	}
	for _, field := range fields.List {
		if cause := a.resultTypeCause(field.Type); cause != "" {
			return unknown("the declared result type is " + cause + ", which the rules do not classify")
		}
	}
	return constant([]string{"every declared result of the enclosing function is a fixed-width scalar"},
		"the function's declared results are fixed-width scalars")
}

// resultTypeCause names why a declared result type is outside the scalar subset,
// or reports nothing when it is one.
//
// The shapes are rejected by their syntax because they are aggregates, pointers,
// or channels by construction; a name is resolved through the checker and asked
// what it denotes, because a name can be an alias for an aggregate or for a type
// parameter.
func (a *analyzer) resultTypeCause(expr ast.Expr) string {
	switch node := expr.(type) {
	case *ast.ParenExpr:
		return a.resultTypeCause(node.X)
	case *ast.StarExpr:
		return "a pointer"
	case *ast.InterfaceType:
		return "an interface"
	case *ast.ArrayType:
		return "a slice or array"
	case *ast.StructType:
		return "a struct"
	case *ast.MapType:
		return "a map"
	case *ast.ChanType:
		return "a channel"
	case *ast.FuncType:
		return "a function"
	}
	typ := a.evidence.typeNameOf(expr)
	if typ == nil {
		if a.packageMode {
			return "a type the checker cannot resolve in the active files"
		}
		return "a type this isolated file cannot resolve"
	}
	if !isFixedWidthScalar(typ) {
		return "a non-scalar named type"
	}
	if a.typeRestsOnBrokenName(typ) {
		return "a name the type checker rejected"
	}
	return ""
}

// enclosingResults returns the result fields of the innermost function that
// lexically holds a statement.
//
// The function comes from discovery's own record of what encloses a node, so a
// statement nested inside a branch or a loop is judged against the function that
// holds it however deep the traversal reaches it.
func (a *analyzer) enclosingResults(stmt ast.Stmt) (*ast.FieldList, bool) {
	discovered := a.nodes[stmt]
	if discovered == nil || discovered.Func == nil {
		return nil, false
	}
	switch node := discovered.Func.Node.(type) {
	case *ast.FuncDecl:
		return node.Type.Results, true
	case *ast.FuncLit:
		return node.Type.Results, true
	default:
		return nil, false
	}
}

// A local var group does a fixed amount of work if every name holds
// a scalar and every explicit initializer has constant cost. Each
// specification without an initializer supplies zero values.
//
// The initializer's own cost is charged here through the shared straight-line sum, the
// same way a short declaration charges it, so `var v = Sum(x)` states that scan's bound
// once and a later read of `v` stays the constant read it is.
func (a *analyzer) classifyDecl(decl *ast.DeclStmt) classification {
	if compileTimeDecl(decl) {
		return unknown("a local type or constant declaration has no per-execution cost to report")
	}
	generic, ok := decl.Decl.(*ast.GenDecl)
	if !ok || generic.Tok != token.VAR {
		return unknown("declaration inside a function body is not a supported constant-time operation")
	}
	if len(generic.Specs) == 0 {
		return unknown("var declaration is not a supported constant-time operation")
	}
	var failed causeSet
	var children []classification
	var hasZero, hasValues bool
	for _, item := range generic.Specs {
		spec, ok := item.(*ast.ValueSpec)
		if !ok || len(spec.Names) == 0 {
			return unknown("var declaration is not a supported constant-time operation")
		}
		if len(spec.Values) == 0 {
			hasZero = true
		} else {
			hasValues = true
			for _, value := range spec.Values {
				child := a.classifyExpr(value)
				children = append(children, child)
				if child.failed() {
					failed.addCause(child.cause)
				}
			}
		}
		for _, name := range spec.Names {
			variable, ok := a.evidence.defs[name].(*types.Var)
			if !ok || !isFixedWidthScalar(variable.Type()) {
				failed.addCause(fmt.Sprintf("the declared %s holds storage that is not fixed-width", name.Name))
			} else if a.typeRestsOnBrokenName(variable.Type()) {
				failed.addCause(fmt.Sprintf("the declared %s holds storage that rests on a name the type "+
					"checker rejected", name.Name))
			}
		}
	}
	if cause := failed.text(); cause != "" {
		return unsupported("var declaration is not a supported constant-time operation", cause)
	}
	// The wording names the shape of the group and not what its initializers cost, so
	// it stays true when one of them grows and the declaration states that growth.
	var evidence string
	switch {
	case hasZero && hasValues:
		evidence = "a fixed number of scalar variables use zero values and initializers the rules proved"
	case hasValues:
		evidence = "a fixed number of scalar variables have initializers the rules proved"
	default:
		evidence = "a fixed number of scalar variables receive their zero values"
	}
	return a.composeStraightLine(
		decl,
		"var declaration",
		"var declaration of supported scalar values",
		[]string{evidence},
		"the declaration evaluates every initializer once and gives each name storage of its own, and performs "+
			"no other operation, so the initializers carry the whole of its cost",
		children...,
	)
}

// classifyExpr classifies one expression per evaluation, memoized per node.
//
// The memo keeps a subexpression shared by several parents — and shared between
// the traversal's expression records and the statements that enclose them — from
// being evaluated more than once.
func (a *analyzer) classifyExpr(expr ast.Expr) classification {
	if cached, ok := a.expressions[expr]; ok {
		return cached
	}
	classified := a.classifyExprOnce(expr)
	a.expressions[expr] = classified
	return classified
}

// classifyExprOnce applies the rules to one expression.
//
// Each rule states the operand shapes it accepts and what it verified. The
// default is unknown: an expression shape the rules do not recognize is never
// constant by default, and a complex expression's result type is never treated as
// sufficient evidence on its own.
func (a *analyzer) classifyExprOnce(expr ast.Expr) classification {
	switch node := expr.(type) {
	case *ast.BinaryExpr:
		return a.classifyBinary(node)
	case *ast.UnaryExpr:
		return a.classifyUnary(node)
	case *ast.CallExpr:
		return a.classifyCall(node)
	case *ast.ParenExpr:
		return a.classifyExpr(node.X)
	case *ast.Ident:
		return a.classifyIdent(node)
	case *ast.BasicLit:
		return a.classifyLiteral(node)
	case *ast.IndexExpr:
		if kind := underlyingOf(a.evidence.typeOf(node.X)); kind == types.Typ[types.String] ||
			kind == types.Typ[types.UntypedString] {
			return a.classifyStringIndex(node)
		}
		return a.classifyIndex(node)
	case *ast.SelectorExpr:
		return a.classifySelector(node)
	default:
		return unknown(fmt.Sprintf("%s is not a supported expression shape", describe(expr)))
	}
}

// String indexing reads a byte. Keep it separate from classifyIndex,
// which also checks the destination of a store.
//
// The string may already exist through a variable or field, or be fixed by the
// source as a literal or a named constant, the way a lookup table is read. A
// computed string is not accepted: its cost of forming is outside the rule.
func (a *analyzer) classifyStringIndex(index *ast.IndexExpr) classification {
	rooted := a.rootedVariable(index.X) != nil
	if !rooted && !a.fixedStringOperand(ast.Unparen(index.X)) {
		return unknown("reading a string byte requires an existing string variable, field or constant")
	}
	if !isInteger(a.evidence.typeOf(index.Index)) {
		return unknown("non-integer index")
	}
	if !a.resolvedScalar(index) {
		return unknown("unresolved byte result")
	}
	evidence := []string{"direct access to an existing string with constant-time bounds checking and no rune decoding"}
	if !rooted {
		evidence = []string{"direct access to a string constant with constant-time bounds checking and no rune decoding"}
	}
	return promote(evidence, "constant-time byte access", a.classifyExpr(index.Index))
}

// Check nil and constant string comparisons before the scalar rules.
// These operands have no general scalar bound of their own.
func (a *analyzer) classifyBinary(binary *ast.BinaryExpr) classification {
	if tested, ok := a.classifyNilCompare(binary); ok {
		return tested
	}
	if class, ok := a.classifyStringComparison(binary); ok {
		return class
	}
	left := a.classifyExpr(binary.X)
	right := a.classifyExpr(binary.Y)
	// Only the parts the rules did not prove are refused here. An operand whose
	// own cost grows is still a proved part: the arithmetic and comparison rules
	// below add it up through the shared combination, while the boolean rule
	// refuses it through its constant-per-evaluation check and the unsupported
	// operator branch stays unknown.
	if cause := unsupportedParts(left, right); cause != "" {
		return unsupported("binary operation is not a supported constant-time operation", cause)
	}

	switch {
	case binary.Op == token.LAND || binary.Op == token.LOR:
		return a.classifyBoolean(binary, left, right)
	case isComparison(binary.Op):
		return a.classifyComparison(binary, left, right)
	case isArithmetic(binary.Op):
		return a.classifyArithmetic(binary, left, right)
	default:
		return unknown(fmt.Sprintf("binary operator %s is not a supported operation", binary.Op))
	}
}

// Only a literal or a name resolved to a constant qualifies. A call
// that looks constant in isolation could resolve differently in a package.
// A constant a checker diagnostic reached does not qualify either: a
// duplicate declaration still leaves go/types holding a usable value for the
// name, so the recovered value alone does not show the source fixed it.
func (a *analyzer) fixedStringOperand(expr ast.Expr) bool {
	switch node := expr.(type) {
	case *ast.BasicLit:
		if node.Kind != token.STRING {
			return false
		}
	case *ast.Ident:
		konst, ok := a.evidence.object(node).(*types.Const)
		if !ok || a.evidence.brokenConstants[konst] {
			return false
		}
	default:
		return false
	}
	value := a.evidence.types[expr].Value
	return value != nil && value.Kind() == gobconstant.String
}

func (a *analyzer) classifyStringComparison(binary *ast.BinaryExpr) (classification, bool) {
	if binary.Op != token.EQL && binary.Op != token.NEQ {
		return classification{}, false
	}
	left, right := ast.Unparen(binary.X), ast.Unparen(binary.Y)
	var variable ast.Expr
	if a.fixedStringOperand(left) {
		variable = right
	} else if a.fixedStringOperand(right) {
		variable = left
	} else {
		return classification{}, false
	}
	if underlyingOf(a.evidence.typeOf(variable)) != types.Typ[types.String] ||
		a.rootedVariable(variable) == nil || !isBooleanType(a.evidence.typeOf(binary)) {
		return classification{}, false
	}
	if discovered := a.nodes[binary]; discovered != nil && a.unsound(discovered) {
		return classification{}, false
	}
	return constant([]string{
		"the constant fixes the maximum number of bytes to compare",
		"a length mismatch decides equality without scanning the input",
	}, "comparison with a fixed string constant"), true
}

// classifyBoolean classifies a short-circuit && or || over two boolean operands.
// Go evaluates the right one only when the left does not decide the result, so
// both must independently carry a tight constant bound per evaluation.
func (a *analyzer) classifyBoolean(binary *ast.BinaryExpr, left, right classification) classification {
	if !isBooleanType(a.evidence.typeOf(binary)) {
		return unknown("the boolean operation does not have a resolved boolean result")
	}
	for _, operand := range []ast.Expr{binary.X, binary.Y} {
		if !a.evidence.resolved(operand) || !isBooleanType(a.evidence.typeOf(operand)) {
			return unknown(describe(operand) + " is not a resolved boolean operand of a " + binary.Op.String())
		}
	}
	if !constantPerEvaluation(left) || !constantPerEvaluation(right) {
		return unsupported("the boolean operation is not a supported constant-time operation",
			"an operand does not carry a tight constant cost per evaluation with real evidence and no input size")
	}
	skipped := "true"
	if binary.Op == token.LAND {
		skipped = "false"
	}
	return promote(
		[]string{"both operands resolve to booleans and each costs Θ(1) per evaluation"},
		fmt.Sprintf("short-circuit %s costs Θ(1). The left operand costs Θ(1). "+
			"If it is %s, Go skips the right operand. Otherwise the right operand also costs Θ(1)", binary.Op, skipped),
		left, right,
	)
}

// classifyComparison classifies a comparison of two resolved scalars.
//
// Comparing integers, floats, booleans, or runes compares fixed-width values.
// Comparing strings, interfaces, or anything else is not: string comparison can
// scan the operands, and an interface comparison may dispatch dynamically.
//
// An operand whose own cost grows composes through the shared straight-line sum,
// the same way arithmetic does: the comparison is one fixed amount of work over
// its two operands, so each operand is charged once where it runs and the two
// lengths add to one bound. The operation is eager, so no operand is ever
// skipped; a short circuit stays the boolean rule's refusal.
func (a *analyzer) classifyComparison(binary *ast.BinaryExpr, left, right classification) classification {
	resultType := a.evidence.typeOf(binary)
	basic, ok := resultType.(*types.Basic)
	if !ok || basic.Info()&types.IsBoolean == 0 {
		return unknown("comparison result is not a resolved boolean")
	}
	for _, operand := range []ast.Expr{binary.X, binary.Y} {
		if !a.isScalarValue(operand) {
			return unknown(fmt.Sprintf("comparing %s is not a supported fixed-width scalar comparison",
				describe(operand)))
		}
	}
	// The shared combination already promotes with the same evidence and reason
	// when no part grows, so the constant path stays one call.
	return a.composeStraightLine(
		binary,
		"comparison",
		"comparison of fixed-width scalar values",
		[]string{"comparison of two resolved fixed-width scalars"},
		"the comparison performs one fixed-width comparison step over its two operands and evaluates each of "+
			"them once, so the operands carry the whole of its cost",
		left, right,
	)
}

// classifyArithmetic classifies arithmetic over two resolved scalars.
//
// Both operands must be resolved fixed-width scalars of the same width class,
// and the operation must be one Go defines for that class. A shift's right
// operand is separately constrained to be a scalar, since shifting by a
// non-scalar is not an operation at all.
//
// The operation is one fixed amount of work over its operands, so the shared
// straight-line sum states its cost: one operand that grows with an input size
// makes the whole operation grow with that same size, and the operands are
// charged once each.
func (a *analyzer) classifyArithmetic(binary *ast.BinaryExpr, left, right classification) classification {
	if !a.resolvedScalar(binary.X) || !a.resolvedScalar(binary.Y) {
		return unknown(fmt.Sprintf("arithmetic on %s and %s is not a supported fixed-width scalar operation",
			describe(binary.X), describe(binary.Y)))
	}
	if !a.sameWidthClass(binary.X, binary.Y) {
		return unknown("arithmetic operands are not of the same fixed-width scalar class")
	}
	return a.composeStraightLine(
		binary,
		"binary operation",
		"fixed-width scalar arithmetic",
		[]string{"arithmetic on two resolved fixed-width scalars of the same class"},
		"the operation performs one fixed-width arithmetic step over its two operands and evaluates each of "+
			"them once, so the operands carry the whole of its cost",
		left, right,
	)
}

// classifyUnary classifies a unary operation over a resolved scalar.
//
// The operator must be one that computes a value from a scalar. Taking an address
// and receiving from a channel are excluded by that test: an address is a pointer,
// and a receive waits for a peer. Neither produces a fixed-width scalar value the
// rules account for.
//
// An operand whose own cost grows composes through the shared straight-line sum,
// the same way arithmetic does: the unary step is one fixed amount of work over
// its operand, so the operand carries the whole of the cost. Where the operand
// grows, the operator's own validity is checked against the operand's type
// before the composition, because the checker can recover a usable type for a
// declaration it rejected.
func (a *analyzer) classifyUnary(unary *ast.UnaryExpr) classification {
	if unary.Op == token.ARROW {
		return unknown("a channel receive is not a supported operand; waiting for a peer is not a " +
			"fixed-width scalar operation")
	}
	if !isScalarUnary(unary.Op) {
		return unknown(fmt.Sprintf("unary operator %s is not a supported fixed-width scalar operation", unary.Op))
	}
	operand := a.classifyExpr(unary.X)
	if operand.failed() {
		return unsupported(fmt.Sprintf("unary operator %s cannot be classified", unary.Op), operand.cause)
	}
	if operand.growing() && !a.unaryOperandValid(unary.Op, unary.X) {
		return unknown(fmt.Sprintf("unary operator %s is not a supported fixed-width scalar operation on %s",
			unary.Op, describe(unary.X)))
	}
	// The shared combination already promotes with the same evidence and reason
	// when no part grows, so the constant path stays one call.
	return a.composeStraightLine(
		unary,
		"unary operation",
		"fixed-width scalar unary operation",
		[]string{"unary operator applied to a resolved fixed-width scalar"},
		"the operation performs one fixed-width unary step over its operand and evaluates it once, so the "+
			"operand carries the whole of its cost",
		operand,
	)
}

// unaryOperandValid reports whether the operand's recovered type is one the
// operator computes over: `+` and `-` over numeric, `^` over integer and `!`
// over boolean, each written with a name the checker accepted.
//
// A growing operand arrives proved, but the operator's own validity rests on the
// type alone, and go/types keeps a usable type for a declaration the checker
// rejected, so the sound name is read here too. The integer and boolean classes
// read the rules' own predicates; the numeric class has no predicate of its own.
func (a *analyzer) unaryOperandValid(op token.Token, expr ast.Expr) bool {
	typ := a.evidence.typeOf(expr)
	if typ == nil || a.typeRestsOnBrokenName(typ) {
		return false
	}
	switch op {
	case token.XOR:
		return isInteger(typ)
	case token.NOT:
		return isBooleanType(typ)
	default:
		basic, ok := underlyingOf(typ).(*types.Basic)
		return ok && basic.Info()&types.IsNumeric != 0
	}
}

// isScalarUnary reports whether an operator computes a value from a scalar.
func isScalarUnary(op token.Token) bool {
	switch op {
	case token.ADD, token.SUB, token.XOR, token.NOT:
		return true
	default:
		return false
	}
}

// Resolve len, cap, min and max by object identity. A type named len, cap,
// min or max denotes a conversion. Calls outside the modeled operations and
// recognized scalar leaves keep an unknown cost.
func (a *analyzer) classifyCall(call *ast.CallExpr) classification {
	if class, ok := a.classifyModeledCall(call); ok {
		return class
	}
	ident, ok := call.Fun.(*ast.Ident)
	if !ok {
		// A selector call the checker bound to a method is the method leaf rule's
		// target; every other selector call keeps the unknown below.
		if class, handled := a.classifyMethodCall(call); handled {
			return class
		}
		return unknown(fmt.Sprintf("call through %s is not resolved to a supported operation",
			describe(call.Fun)))
	}
	if name := ident.Name; name == "len" || name == "cap" {
		switch {
		case a.evidence.isBuiltin(ident):
			return a.classifyDescriptorRead(name, call)
		case !a.evidence.isConversion(ident):
			return unknown(fmt.Sprintf("%s is not the predeclared built-in at this position; the name is shadowed here",
				name))
		}
	}
	// Only the universe built-in earns the selection rule; a shadowed min or
	// max keeps the ordinary conversion and leaf dispatch below.
	if name := ident.Name; (name == "min" || name == "max") && a.evidence.isBuiltin(ident) {
		return a.classifyMinMax(name, call)
	}
	// The predeclared copy states what it does to storage and proves no cost from
	// it, so the relationship is read here, before the ordinary dispatch refuses
	// the call for want of a callee. A call the copy rule does not explain keeps
	// that refusal below.
	if class, ok := a.classifyCopyCall(call); ok {
		return class
	}
	if a.evidence.isConversion(ident) {
		return a.classifyConversion(ident, call)
	}
	// A proved scan helper is not a scalar leaf, so this is read before the leaf
	// rule refuses the callee: the call composes the helper's proved traversal into
	// the caller's own size wherever the expression holds it.
	if class, ok := a.classifyScanHelperCall(call); ok {
		return class
	}
	if class, ok := a.classifyLeafCall(ident, call); ok {
		return class
	}
	// A built-in has no callee body to read, so the ordinary refusal misnames the
	// gap. What is missing is a time bound for this use, and only for the binding
	// the checker resolved in this file.
	if a.evidence.isBuiltin(ident) {
		return unknown(fmt.Sprintf("no time bound is established here for the built-in %s as resolved in "+
			"the checked source", ident.Name))
	}
	return unknown(fmt.Sprintf("call to %s is not a supported operation; the cost of a call belongs to "+
		"its callee, which this analysis does not read", ident.Name))
}

// The predeclared binding was checked in this file. An unchecked
// sibling can still shadow the name.
func (a *analyzer) classifyDescriptorRead(name string, call *ast.CallExpr) classification {
	field, assumption := "length", lenShadowAssumption
	evidence := []string{name + " resolved to the predeclared built-in by the checker"}
	if name == "cap" {
		field, assumption = "capacity", capShadowAssumption
		evidence = append(evidence, "the capacity is one fixed-width field of the slice descriptor, read in place")
	}
	if call.Ellipsis.IsValid() {
		return unknown(fmt.Sprintf("%s is called with an ellipsis, which is malformed, so the invocation is not "+
			"the supported one-argument form", name))
	}
	if len(call.Args) != 1 {
		return unknown(fmt.Sprintf("%s is called with the wrong number of arguments, so the operation is not the "+
			"supported one-argument form", name))
	}
	argument := call.Args[0]
	kind := underlyingOf(a.evidence.typeOf(argument))
	if name == "len" && (kind == types.Typ[types.String] || kind == types.Typ[types.UntypedString]) {
		// Reading a string length is constant work. Computing the string can cost more.
		if kind == types.Typ[types.UntypedString] || a.rootedVariable(argument) == nil {
			return unknown(fmt.Sprintf("the string length rule requires a variable or field. It cannot "+
				"establish the cost of len on %s", describe(argument)))
		}
		return conditionalConstant(append(evidence,
			"the checker resolved the string variable or field",
			"the string descriptor stores the byte length, so len reads it without scanning or decoding the string",
		), []string{lenNamedShadowAssumption},
			"len reads the byte length of an existing string")
	}
	if _, ok := kind.(*types.Map); ok && name == "len" {
		if !validDescriptorType(kind) {
			return unknown("the map length rule needs a valid key type and value type")
		}
		if a.rootedVariable(argument) == nil {
			return unknown("the map length rule requires a variable or field so the cost of obtaining the map is known")
		}
		return conditionalConstant(append(evidence,
			"the checker resolved the map variable or field",
			"len returns zero for a nil map and reads the stored entry count otherwise",
			"the count needs no key hashing or traversal of entries",
		), []string{lenNamedShadowAssumption, mapEntryCountAssumption},
			"len reads the entry count of an existing map")
	}
	if _, ok := kind.(*types.Slice); !ok {
		return unknown(fmt.Sprintf("%s is applied to %s, which is not a slice; its %s is not a descriptor load",
			name, describe(argument), field))
	}
	operand := a.referenceClassification(argument)
	if operand.failed() {
		return unsupported(name+" cannot be classified because its operand cannot", operand.cause)
	}
	return conditionalConstant(
		evidence,
		appendAssumptions(operand.assumptions, assumption),
		// The reason states the read, not the condition: settlement replaces
		// the shadow assumption without reading reason text, so an established
		// bound keeps this neutral wording.
		name+" of a slice, which reads its "+field+" from the slice descriptor",
	)
}

// lenShadowAssumption preserves the wording used for length alone.
const lenShadowAssumption = "the predeclared name is not shadowed by a declaration in another file of the " +
	"same package, which this analysis cannot read"

// lenNamedShadowAssumption distinguishes len from cap in mixed reports.
const lenNamedShadowAssumption = "the predeclared len is not shadowed by a declaration in another file of the " +
	"same package, which this analysis cannot read"

// capShadowAssumption qualifies a capacity read.
const capShadowAssumption = "the predeclared cap is not shadowed by a declaration in another file of the " +
	"same package, which this analysis cannot read"

// Reading a stored count has a different cost model from a key lookup.
const mapEntryCountAssumption = "the map implementation maintains an entry count readable in constant time"

// Leaf and traversal proofs need a known constant. The checker can
// resolve a constant's type even when its value depends on an unloaded import,
// and it holds a usable value for a constant it rejected by name or value
// expression, so the known value and the broken-constant index decide this
// separately: the first asks the checker for a count, the second asks whether
// the checker vouched for the declaration that states one.
func (a *analyzer) knownScalarConstant(ident *ast.Ident) bool {
	konst, ok := a.evidence.object(ident).(*types.Const)
	if !ok || a.evidence.brokenConstants[konst] {
		return false
	}
	if !a.resolvedScalar(ident) {
		return false
	}
	value := a.evidence.types[ident].Value
	return value != nil && value.Kind() != gobconstant.Unknown
}

// A resolved type is enough to charge for a scalar read. The stricter
// operand rule above also requires a known value, and a constant the
// broken-constant index reaches refuses the read whatever its recovered value
// looks like: a duplicate declaration still leaves one usable, so the
// recovered value alone does not show the source fixed it. A variable the
// broken-variable index reaches — one the source declares twice, or an inferred
// declaration derived from a rejected name — refuses the read by the checker's
// own object, for the recovered type does not show which storage the name
// names. A variable whose own type is a name the broken-name index reaches is
// refused the same way: the recovered type alone does not show the source
// declared it soundly.
func (a *analyzer) classifyIdent(ident *ast.Ident) classification {
	if !a.resolvedScalar(ident) {
		return unknown(fmt.Sprintf("%s is not a resolved fixed-width scalar", describe(ident)))
	}
	if konst, ok := a.evidence.object(ident).(*types.Const); ok {
		if a.evidence.brokenConstants[konst] {
			return unknown(fmt.Sprintf("%s rests on a name the type checker rejected, so the source does not "+
				"fix a value for it and no cost is established for reading it", describe(ident)))
		}
		return constant(
			[]string{"the scalar constant requires no runtime initialization or mutable storage"},
			"use of a scalar constant",
		)
	}
	if variable, ok := a.evidence.object(ident).(*types.Var); ok && a.evidence.brokenVariables[variable] {
		return unknown(fmt.Sprintf("%s names a variable the type checker rejected or one that "+
			"depends on a rejected declaration, so no cost is established for reading it", describe(ident)))
	}
	if a.typeRestsOnBrokenName(a.evidence.typeOf(ident)) {
		return unknown(fmt.Sprintf("%s rests on a name the type checker rejected, so no cost is established "+
			"for reading it", describe(ident)))
	}
	return constant(
		[]string{"the identifier resolves to a fixed-width scalar variable"},
		"read of a fixed-width scalar variable",
	)
}

// classifyLiteral handles fixed-width numeric and rune literals. String
// constants have separate whole-return rules. Go treats true and false as
// identifiers. Keep literal values out of reasons to bound report size.
func (a *analyzer) classifyLiteral(literal *ast.BasicLit) classification {
	switch literal.Kind {
	case token.INT, token.FLOAT, token.IMAG, token.CHAR:
		return constant(
			[]string{"the literal is a fixed-width numeric or rune constant"},
			"fixed-width scalar literal",
		)
	default:
		return unknown(fmt.Sprintf("a %s is not a supported fixed-width scalar", literalName(literal.Kind)))
	}
}

// classifyIndex classifies a scalar index into a slice, an array, or an array
// reached through one pointer.
//
// The base must be a resolved slice or array whose value is a plain reference, the
// index a resolved scalar, and the element a fixed-width scalar. Bounds checking
// and address arithmetic are constant for either container and neither depends on
// the container's length, which is why this stays constant even for a long slice;
// what the element holds is a separate question, and reading an aggregate element
// copies it.
//
// Indexing a pointer to an array, p[i], is shorthand for (*p)[i], so the subscript
// keeps the cost of indexing the array itself plus one constant implicit
// indirection. Only a single pointer level is unwrapped, and only when the base is
// a plain reference; the rule claims nothing about whether the index is in range.
func (a *analyzer) classifyIndex(index *ast.IndexExpr) classification {
	baseType := underlyingOf(a.evidence.typeOf(index.X))
	indirect := false
	switch ptr := baseType.(type) {
	case *types.Slice, *types.Array:
	case *types.Pointer:
		if _, ok := underlyingOf(ptr.Elem()).(*types.Array); !ok {
			return unknown(fmt.Sprintf("indexing %s is not a supported slice or array indexing operation",
				describe(index.X)))
		}
		if !a.isValueReference(index.X) {
			return unknown(fmt.Sprintf("indexing %s is not a plain reference to an array", describe(index.X)))
		}
		indirect = true
	default:
		return unknown(fmt.Sprintf("indexing %s is not a supported slice or array indexing operation",
			describe(index.X)))
	}
	if !a.resolvedScalar(index.Index) {
		return unknown(fmt.Sprintf("indexing with %s is not a resolved scalar index", describe(index.Index)))
	}
	// The element is storage the read copies. A name the checker rejected still
	// leaves go/types holding a usable scalar type for it, so the element declines
	// by the name it rests on rather than by a width it does have. The index
	// operand is classified below, and a name it reaches refuses that read on its
	// own.
	if elem := a.evidence.typeOf(index); !isFixedWidthScalar(elem) {
		return unknown(fmt.Sprintf("the element at %s is not a fixed-width scalar, so reading it copies "+
			"storage the rules classify no bound for", describe(index)))
	} else if a.typeRestsOnBrokenName(elem) {
		return unknown(fmt.Sprintf("the element at %s holds storage that rests on a name the type checker "+
			"rejected, so reading it copies storage the rules classify no bound for", describe(index)))
	}
	// Evaluating an index expression includes evaluating both its base and its
	// index, so the result carries what either of them depends on. The base is
	// the container and the index is the operand, so they are accounted for
	// differently.
	base := a.referenceClassification(index.X)
	subscript := a.classifyExpr(index.Index)
	var failed causeSet
	failed.add(base)
	failed.add(subscript)
	if cause := failed.text(); cause != "" {
		return unsupported("indexing cannot be classified because part of it cannot", cause)
	}
	evidence := []string{
		"the base is a slice or array of resolved type",
		"the index is a resolved scalar",
		"bounds checking and address arithmetic are constant for both",
	}
	reason := "scalar indexing of a slice or array"
	if indirect {
		evidence = []string{
			"the base is a pointer to an array of resolved type",
			"the subscript is indirect array indexing",
			"the implicit indirection is constant",
			"the index is a resolved scalar",
			"bounds checking and address arithmetic are constant",
		}
		reason = "scalar indexing of an array through a pointer"
	}
	return promote(evidence, reason, base, subscript)
}

// classifySelector checks a fixed-width scalar field and the cost of
// reaching it. The same checks apply when the field is a store target.
func (a *analyzer) classifySelector(selector *ast.SelectorExpr) classification {
	if !a.evidence.isResolvedSelector(selector) {
		return unknown(fmt.Sprintf("%s is not resolved; the operation depends on an unresolved import or receiver",
			describe(selector)))
	}
	if !a.resolvedScalar(selector) {
		return unknown(fmt.Sprintf("%s selects storage that is not a resolved fixed-width scalar",
			describe(selector)))
	}
	// A duplicate field still leaves the selection resolving to one recovered
	// field object, and the source declares the name twice, so no single checked
	// field names the storage: the read, and a store through this same rule,
	// refuses the exact field object the selection resolved. An unrelated field
	// of the same struct is a different object and keeps its proof.
	if selection := a.evidence.selections[selector]; selection != nil {
		if field, ok := selection.Obj().(*types.Var); ok && a.evidence.brokenVariables[field] {
			return unknown(fmt.Sprintf("%s selects a field the type checker rejected, so no cost is "+
				"established for the field read", describe(selector)))
		}
	}
	// The field's own type is an evidence input like the read itself: a rejected
	// name still leaves go/types holding a usable scalar type, so the field read
	// refuses the broken-name index the same way the identifier read does. A
	// sound field of a struct that mentions a faulty type elsewhere keeps its
	// proof, because the index is keyed by the checker's object, not the
	// struct's spelling.
	if a.typeRestsOnBrokenName(a.evidence.typeOf(selector)) {
		return unknown(fmt.Sprintf("%s rests on a name the type checker rejected, so no cost is established "+
			"for the field read", describe(selector)))
	}
	if class, ok := a.classifyIndexedField(selector); ok {
		return class
	}
	base := a.referenceClassification(selector.X)
	if base.failed() {
		return unsupported("the selected field cannot be classified because the receiver cannot", base.cause)
	}
	return promote(
		[]string{"the selector resolves to a fixed-width scalar field"},
		"read of a fixed-width scalar field",
		base,
	)
}

// For rows[i].Key, indexing and a fixed field offset locate Key without
// copying the entire row. Computing i can still dominate the access.
func (a *analyzer) classifyIndexedField(selector *ast.SelectorExpr) (classification, bool) {
	index, ok := selector.X.(*ast.IndexExpr)
	if !ok {
		return classification{}, false
	}
	slice, ok := underlyingOf(a.evidence.typeOf(index.X)).(*types.Slice)
	if !ok {
		return classification{}, false
	}
	if _, ok := underlyingOf(slice.Elem()).(*types.Struct); !ok {
		return classification{}, false
	}
	selection := a.evidence.selections[selector]
	if selection == nil || selection.Kind() != types.FieldVal || len(selection.Index()) != 1 {
		return classification{}, false
	}
	if !a.isValueReference(index.X) {
		return unknown(fmt.Sprintf("the slice in %s is not a plain reference", describe(selector))), true
	}
	if !isInteger(a.evidence.typeOf(index.Index)) {
		return unknown(fmt.Sprintf("%s is not a resolved integer subscript", describe(index.Index))), true
	}
	return promote(
		[]string{
			"the slice element has a direct fixed-width scalar field at a fixed offset",
			"the cost includes computing the index, checking bounds and locating the field",
		},
		"access to a scalar field of a slice element",
		a.classifyExpr(index.Index),
	), true
}

// destination classifies the storage a store writes to.
//
// A store evaluates its target exactly as a read of it does, so the target is
// classified by the rule for the shape it has: an index with a supported base and
// index, a field of a supported receiver, or a variable. Anything else — a map
// entry, a channel, an aggregate, an index whose base or subscript performs work
// this analysis cannot account for — is unsupported, and the reason says which.
func (a *analyzer) destination(target ast.Expr) classification {
	switch node := target.(type) {
	case *ast.Ident:
		if node.Name == "_" {
			// The blank identifier is not storage. What the assignment costs is
			// accounted for by its right-hand side, which is classified on its
			// own; the store itself performs nothing.
			return constant([]string{"assigning to the blank identifier stores nothing"},
				"the blank identifier is not storage")
		}
		variable, ok := a.evidence.object(node).(*types.Var)
		if !ok || !isFixedWidthScalar(variable.Type()) {
			return unknown(fmt.Sprintf("%s holds storage that is not fixed-width", describe(node)))
		}
		// The store writes the storage the name names, so a name the broken-variable
		// index reaches refuses it by the checker's own object.
		if a.evidence.brokenVariables[variable] {
			return unknown(fmt.Sprintf("%s names a variable the type checker rejected or one that "+
				"depends on a rejected declaration, so no cost is established for storing into it",
				describe(node)))
		}
		if a.typeRestsOnBrokenName(variable.Type()) {
			return unknown(fmt.Sprintf("%s holds storage that rests on a name the type checker rejected",
				describe(node)))
		}
		return constant([]string{"the destination is a fixed-width scalar variable"},
			"store into a fixed-width scalar variable")
	case *ast.IndexExpr:
		return a.classifyIndex(node)
	case *ast.SelectorExpr:
		return a.classifySelector(node)
	default:
		return unknown(fmt.Sprintf("%s is not a storage shape the rules support", describe(target)))
	}
}
