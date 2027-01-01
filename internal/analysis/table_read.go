package analysis

import (
	"go/ast"
	"go/types"
)

// A constant-table read is a direct call to one local scalar helper whose whole
// body reads elements of constant string tables. The helper is one of the
// shapes the ordinary rules already bound — a single return, or the guard chain
// that accumulates a scalar into a named result — and its return reads at least
// one element of a constant the source fixes as a string, while every other
// index the body holds reads one of those constants too. Every other call the
// helper holds must be one the checker verified as a fixed-width scalar
// conversion, which is what keeps a cycle and a dynamic dispatch out of the
// rule.
//
// The rule speaks for the callers of these declarations only. A declaration keeps
// the bound its own rules already give it, a scalar leaf, a method leaf and an
// unsigned word transform keep their own indexes and their own wording, no
// storage measure is stated, no bounds safety is claimed for the table index, no
// method extends it, and no name, package or standard-library identity takes
// part.
//
// One caller-side premise reads the same verdict. The index the body writes is not
// proved safe, so a call of one of these declarations may end the invocation early,
// and the completion premise beside a growing part refuses such a call like the
// index it hides. A constant operation keeps the constant it always carried.

// tableChain settles, by checker object, whether one free function of the
// analyzed scope is a constant-table read.
//
// One chain is shared by every file of a selection, and each candidate keeps the
// analyzer of the file that declares it, so a proof reads the syntax, the
// discovery records and the diagnostics of its own declaration whichever file
// asks for it. Resolution is lazy: the proof waits for the first call that needs
// it, which is after the broken-name index has closed over the whole selection,
// so no file order and no declaration order decides a verdict. Each candidate's
// verdict is settled once and cached, refusal included.
type tableChain struct {
	// entries holds every declaration the signature gate admits, with the
	// analyzer that owns its file. A missing key holds no candidate.
	entries map[*types.Func]*tableEntry
}

// tableEntry is one declaration the rule can consider, with the analyzer that
// owns the file it is declared in and the verdict of its single proof.
type tableEntry struct {
	owner       *analyzer
	declaration *ast.FuncDecl
	// proof is nil until the first call that needs it settles the entry, and
	// holds the verdict afterwards, refusal included, so no declaration is
	// proved twice.
	proof *tableProof
}

// tableProof is the settled verdict of one candidate: the bound one invocation
// of a proved constant-table read carries, and the number of table elements the
// declaration's own source reads at most.
type tableProof struct {
	bound classification
	reads int
	ok    bool
}

func newTableChain() *tableChain {
	return &tableChain{entries: map[*types.Func]*tableEntry{}}
}

// register records one candidate. The signature gate is cheap and stable, so it
// runs here and the body proof waits for the first call that needs it. A method
// and a declaration this shape does not describe are not candidates at all.
func (c *tableChain) register(function *types.Func, owner *analyzer, declaration *ast.FuncDecl) {
	if !tableSignature(function) {
		return
	}
	c.entries[function] = &tableEntry{owner: owner, declaration: declaration}
}

// proved reports the settled verdict of one function: the bound one invocation
// takes when its whole declaration is a constant-table read, the number of
// table elements the source reads at most, and whether the proof ran. The entry
// caches the verdict, refusal included, so no declaration is proved twice.
func (c *tableChain) proved(function *types.Func) tableProof {
	entry, considered := c.entries[function]
	if !considered {
		return tableProof{}
	}
	if entry.proof == nil {
		bound, reads, ok := entry.owner.proveTableRead(entry.declaration)
		entry.proof = &tableProof{bound: bound, reads: reads, ok: ok}
	}
	return *entry.proof
}

// proveTableRead decides whether one candidate declaration is a constant-table
// read. The signature was settled when the declaration was registered, so what
// remains is the declaration's own health, the one walk that settles the body's
// calls, constants and tables, the shape, and the cost the ordinary rules give
// it.
//
// The walk refuses the proof before any statement is classified, so a refused
// declaration leaves no classification of its statements behind. Every
// statement that remains is then cost by the ordinary rules, which is what keeps
// this rule from admitting an operation the rest of the analyzer refuses, and
// what carries the conversion assumptions the call has to keep.
func (a *analyzer) proveTableRead(declaration *ast.FuncDecl) (classification, int, bool) {
	if declaration == nil || declaration.Body == nil || declaration.Recv != nil {
		return classification{}, 0, false
	}
	// The proof rests on the scalar types the checker recovers, and a helper proof
	// is read by a caller in another declaration, so the shared semantic premise
	// decides it here rather than at the declaration's own record.
	if _, valid := a.semanticValidity(declaration); !valid {
		return classification{}, 0, false
	}
	list := declaration.Body.List
	if len(list) == 0 {
		return classification{}, 0, false
	}
	closing, ok := list[len(list)-1].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return classification{}, 0, false
	}
	reads, returned, ok := a.scanTableBody(declaration.Body, closing)
	if !ok || returned == 0 {
		return classification{}, 0, false
	}
	if len(list) == 1 {
		bound, ok := tableReadBound(a.classifyStatement(closing))
		return bound, reads, ok
	}
	// The guard chain is the rule of the M25 family and reads a named result, so
	// its own proof decides that shape and this one only reads what it concluded.
	proved, ok := a.composeGuardAccumulation(declaration)
	if !ok {
		return classification{}, 0, false
	}
	bound, ok := tableReadBound(proved)
	return bound, reads, ok
}

// tableReadBound keeps the bound the ordinary rules give one proved body. The
// shape must be a constant per evaluation, and a conditional one keeps every
// assumption it carries, so the call states them too and only an intact active
// directory can discharge them.
func tableReadBound(class classification) (classification, bool) {
	if !constantPerEvaluation(class) {
		return classification{}, false
	}
	return class, true
}

// tableSignature reports whether one free function declares the shape of a
// constant-table read: no receiver, no type parameters and no variadic
// parameter, exactly one named nonblank parameter of fixed-width scalar type, and
// one result of fixed-width scalar type.
//
// The result may be named or not: the guard chain writes a named one and the
// single-return shape hands an unnamed one back. Both widths come from the scalar
// types the checker recovered, so no spelling, package or size the source writes
// takes part.
func tableSignature(function *types.Func) bool {
	signature := function.Signature()
	if signature == nil || signature.Recv() != nil || signature.Variadic() {
		return false
	}
	if signature.TypeParams().Len() != 0 {
		return false
	}
	parameters := signature.Params()
	if parameters.Len() != 1 {
		return false
	}
	parameter := parameters.At(0)
	if unnamed(parameter.Name()) || !isFixedWidthScalar(parameter.Type()) {
		return false
	}
	results := signature.Results()
	return results.Len() == 1 && isFixedWidthScalar(results.At(0).Type())
}

// scalarConversion reports whether one call is the fixed-width scalar conversion
// the ordinary rules already cost, by the checker's own object and the same
// operand gate the conversion rule applies. A conversion names a type, so it
// dispatches nothing and enters no callee, and this gate is also what keeps a
// cycle from proving itself: no helper the rule admits can reach another one, so
// a cycle refuses at the walk instead of at a proof in progress.
func (a *analyzer) scalarConversion(call *ast.CallExpr) bool {
	ident, ok := ast.Unparen(call.Fun).(*ast.Ident)
	if !ok || !a.evidence.isConversion(ident) {
		return false
	}
	_, refusal := a.conversionOperands(ident.Name, call)
	return refusal == ""
}

// scanTableBody settles one body in a single walk: every call must be one the
// checker verified as a fixed-width scalar conversion, every constant the body
// names — an index subject, an offset, a guard condition — must be one no
// checker diagnostic reaches, and every index expression must read an element of
// a constant string the checker resolved to a compile-time value that no
// diagnostic reaches. The walk short circuits on the first refusal. The first
// count is the number of index expressions the body writes, and the proof refuses
// a body whose returned expression holds none; the second is those the closing
// return holds, located by source position. The count is the source's own: the
// body holds no loop, each guard runs at most once and the return runs once, so
// one invocation reads each index expression at most one time.
func (a *analyzer) scanTableBody(body *ast.BlockStmt, closing *ast.ReturnStmt) (reads, returned int, sound bool) {
	sound = true
	ast.Inspect(body, func(node ast.Node) bool {
		if !sound {
			return false
		}
		switch node := node.(type) {
		case *ast.CallExpr:
			sound = a.scalarConversion(node)
		case *ast.Ident:
			if konst, ok := a.evidence.object(node).(*types.Const); ok {
				sound = !a.evidence.brokenConstants[konst]
			}
		case *ast.IndexExpr:
			reads++
			if node.Pos() >= closing.Pos() && node.Pos() < closing.End() {
				returned++
			}
			sound = a.soundTableSubject(ast.Unparen(node.X))
		}
		return sound
	})
	return reads, returned, sound
}

// soundTableSubject reports whether one index subject is a constant the checker
// resolved to a compile-time string value that no checker diagnostic reaches. A
// variable, a field, a computed string, an array or a slice the source does not
// fix as a constant states no value the rule can vouch for.
func (a *analyzer) soundTableSubject(subject ast.Expr) bool {
	ident, ok := subject.(*ast.Ident)
	if !ok {
		return false
	}
	table, ok := a.evidence.object(ident).(*types.Const)
	return ok && a.fixedStringOperand(subject) && !a.evidence.brokenConstants[table]
}
