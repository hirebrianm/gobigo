package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// For c.mu.Lock(); defer c.mu.Unlock(); return c.cursor, go/types identifies
// the direct fields c.mu and c.cursor even when the unloaded import leaves the
// sync.Mutex type and its methods unresolved. Match the field definitions, the
// qualifier the mutex is declared behind and the receiver's own objects before
// assuming a signature.

const syncPath = "sync"

// A blank name provides no callable binding. The method must acquire the one
// mutex of its receiver, register that same mutex's release through a defer and
// return one other direct field, in that order, with no other statement, guard
// or work. The one admitted exception is the leading nil guard the pointer load
// rule already proves, ahead of the same three statements. Its one return hands
// back either the predeclared nil itself or one predeclared boolean.
func (a *analyzer) composeLockedGetter(declaration *ast.FuncDecl) (classification, bool) {
	if declaration == nil || declaration.Body == nil || declaration.Name.Name == "_" ||
		declaration.Recv == nil || len(declaration.Recv.List) != 1 ||
		declaration.Type.TypeParams != nil {
		return classification{}, false
	}
	if params := declaration.Type.Params; params != nil && len(params.List) != 0 {
		return classification{}, false
	}
	results := declaration.Type.Results
	if results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 {
		return classification{}, false
	}
	receiver, structure, ok := a.atomicReceiver(declaration)
	if !ok {
		return classification{}, false
	}
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok || function == nil || function.Signature().Results().Len() != 1 {
		return classification{}, false
	}
	lock, release, closing, mode, ok := lockedGetterBody(declaration.Body.List)
	var guardExit *ast.ReturnStmt
	var guardName string
	if !ok {
		// The body is not the bare three statements. Only the two four-statement
		// shapes read a leading nil guard ahead of them: the guard must pass the
		// nil test's own proof, and the three statements that follow it must
		// already match the bare proof. The guard's one return then hands back
		// either the predeclared nil itself or one predeclared boolean.
		if guardExit, guardName, ok = a.lockedGetterGuard(declaration.Body.List, receiver); !ok {
			guardExit, guardName, ok = a.lockedGetterBoolGuard(declaration.Body.List, receiver, function)
			if !ok {
				return classification{}, false
			}
		}
		lock, release, closing, mode, ok = lockedGetterBody(declaration.Body.List[1:])
		if !ok {
			return classification{}, false
		}
	}
	mutex, ok := a.lockedGetterMutexField(lock, mode, receiver, structure)
	if !ok {
		return classification{}, false
	}
	// The release must run on the same mutex field by object identity: a second
	// mutex, even one declared the same way, is not the field this proof holds.
	other, ok := a.lockedGetterMutexField(release, mode, receiver, structure)
	if !ok || other != mutex {
		return classification{}, false
	}
	if !a.lockedGetterResult(function, closing, receiver, structure) {
		return classification{}, false
	}
	var guardClass classification
	if guardName != "" {
		// The guard's own return runs only on the nil path and acquires nothing,
		// so no part of the lock model reaches it. The nil form hands the
		// predeclared nil back, so the result must be one the nil test admits: a
		// nil-comparable descriptor, never a scalar, and the return carries the
		// nil comparison's conditional bound. The boolean form hands one
		// predeclared boolean back, so the declared result must be a valid
		// boolean, and the return carries the one shadow assumption of that
		// name alone.
		if guardName == nilGuardName {
			if !nilComparable(function.Signature().Results().At(0).Type()) {
				return classification{}, false
			}
			guardClass, ok = a.valueReturnProof(function.Signature(), guardExit.Results[0])
			if !ok {
				return classification{}, false
			}
		} else {
			guardClass = conditionalConstant(
				lockedGetterBoolGuardReturnEvidence(guardName),
				[]string{lockedGetterBoolShadowAssumption(guardName)},
				"return of the predeclared "+guardName+" into a fixed-size boolean")
		}
	}
	if a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	a.modeledOperation = true
	// The copy the return performs is the one part of the proof the unloaded
	// import does not condition, so the return statement carries its own
	// established bound, on evidence of its own and with no assumption. The
	// walk still classifies the two lock calls and the defer by the rules they
	// already have, and this rule changes none of them and shares no memo with
	// them. Only the whole declaration carries the modeled bound, and the report
	// records the modeled operation only once the whole proof holds.
	a.statements[closing] = constant(lockedGetterReturnEvidence(), lockedGetterReturnReason)
	if guardName != "" {
		a.statements[guardExit] = guardClass
		assumptions := []string{nilShadowAssumption, lockedGetterGuardedAssumption(mode)}
		if guardName != nilGuardName {
			assumptions = append(assumptions, lockedGetterBoolShadowAssumption(guardName))
		}
		return conditionalConstant(
			lockedGetterDeclarationEvidence(declaration.Name.Name, mutex.Name(), mode,
				isFixedWidthScalar(function.Signature().Results().At(0).Type()), guardName),
			assumptions,
			lockedGetterGuardedDeclarationReason(mode, guardName)), true
	}
	return conditionalConstant(
		lockedGetterDeclarationEvidence(declaration.Name.Name, mutex.Name(), mode,
			isFixedWidthScalar(function.Signature().Results().At(0).Type()), ""),
		[]string{lockedGetterAssumption(mode)},
		lockedGetterDeclarationReason(mode)), true
}

// nilGuardName is the name the nil-guarded form's early return hands back; the
// boolean form's hands back "true" or "false".
const nilGuardName = "nil"

// lockedGetterGuard accepts the one leading nil-guard shape ahead of the three
// admitted statements and returns the guard's own nil return node together with
// the name it hands back. The whole body must hold exactly four statements: the
// guard — one equality test of the receiver itself against the predeclared nil,
// in either order, and one return of the predeclared nil itself — and then the
// three statements the bare proof matches. A statement before the guard, a
// guard anywhere else in the body, or any other near miss refuses.
func (a *analyzer) lockedGetterGuard(list []ast.Stmt, receiver *types.Var) (*ast.ReturnStmt, string, bool) {
	branch, ok := a.lockedGetterNilTest(list, receiver)
	if !ok {
		return nil, "", false
	}
	exit, ok := lockedGetterGuardExit(branch)
	if !ok || len(exit.Results) != 1 || !a.isNilLiteral(exit.Results[0]) {
		return nil, "", false
	}
	return exit, nilGuardName, true
}

// lockedGetterBoolGuard accepts the one boolean-guard shape ahead of the three
// admitted statements and returns the guard's own return node together with the
// name of the predeclared boolean it hands back. The shape is the nil guard's
// with one substitution: the test still passes the general nil comparison rule,
// but the guard's one statement returns the predeclared true or the predeclared
// false — by the checker's own object, so a declaration that shadows the name
// and any other constant expression refuse — and the declared result must be a
// valid boolean, a named boolean included.
func (a *analyzer) lockedGetterBoolGuard(list []ast.Stmt, receiver *types.Var,
	function *types.Func) (*ast.ReturnStmt, string, bool) {
	if !isBooleanType(function.Signature().Results().At(0).Type()) {
		return nil, "", false
	}
	branch, ok := a.lockedGetterNilTest(list, receiver)
	if !ok {
		return nil, "", false
	}
	exit, ok := lockedGetterGuardExit(branch)
	if !ok {
		return nil, "", false
	}
	for _, name := range []string{"true", "false"} {
		if a.predeclaredReturn(exit, types.Universe.Lookup(name)) {
			return exit, name, true
		}
	}
	return nil, "", false
}

// lockedGetterNilTest proves the leading guard's nil test the way the pointer
// load rule's own proof does: one equality test of the receiver itself against
// the predeclared nil, with nil on either side, in a plain if with no
// initializer and no else arm, and a branch body of exactly one statement. A
// test of any object but the receiver, or any other near miss, refuses. It
// returns the branch so the caller reads the one statement inside.
func (a *analyzer) lockedGetterNilTest(list []ast.Stmt, receiver *types.Var) (*ast.IfStmt, bool) {
	if len(list) != 4 {
		return nil, false
	}
	branch, ok := list[0].(*ast.IfStmt)
	if !ok || branch.Init != nil || branch.Else != nil || branch.Body == nil ||
		len(branch.Body.List) != 1 {
		return nil, false
	}
	binary, ok := branch.Cond.(*ast.BinaryExpr)
	if !ok || binary.Op != token.EQL {
		return nil, false
	}
	// Exactly one operand is the predeclared nil; the other must be the receiver
	// itself by object identity, so a foreign variable, a field and a declaration
	// that shadows nil all refuse.
	tested, ok := a.nilTestOperand(binary)
	if !ok || a.objectOf(ast.Unparen(tested)) != receiver {
		return nil, false
	}
	if _, ok := a.classifyNilCompare(binary); !ok {
		return nil, false
	}
	return branch, true
}

// lockedGetterGuardExit reads the guard branch's one statement. The nil test
// has proved the branch's exact shape, so this assertion cannot miss.
func lockedGetterGuardExit(branch *ast.IfStmt) (*ast.ReturnStmt, bool) {
	exit, ok := branch.Body.List[0].(*ast.ReturnStmt)
	return exit, ok
}

// lockedGetterMode is one admitted lock shape: the sync member the mutex
// field must declare and the zero-argument method pair that acquires and
// releases it. The writer pair is the rule's original shape; the read pair is
// the same proof over sync.RWMutex's read side.
type lockedGetterMode struct {
	member  string
	lock    string
	release string
}

var (
	lockedGetterWriter = lockedGetterMode{member: "Mutex", lock: "Lock", release: "Unlock"}
	lockedGetterReader = lockedGetterMode{member: "RWMutex", lock: "RLock", release: "RUnlock"}
)

// lockedGetterModeOf requires a matching acquisition and release. RWMutex
// has all four methods, so even a mismatched pair can type-check. The field
// check below also restricts Lock and Unlock to sync.Mutex.
func lockedGetterModeOf(lockName, releaseName string) (lockedGetterMode, bool) {
	if lockName == "RLock" && releaseName == "RUnlock" {
		return lockedGetterReader, true
	}
	if lockName == "Lock" && releaseName == "Unlock" {
		return lockedGetterWriter, true
	}
	return lockedGetterMode{}, false
}

// lockedGetterBody requires the whole body to be exactly the three statements
// the rule admits, in order — one zero-argument acquisition call, one deferred
// zero-argument release call and one single-result return — and returns the
// nodes the proof reads together with the one coherent mode the pair names.
func lockedGetterBody(list []ast.Stmt) (
	*ast.CallExpr, *ast.CallExpr, *ast.ReturnStmt, lockedGetterMode, bool) {
	if len(list) != 3 {
		return nil, nil, nil, lockedGetterMode{}, false
	}
	lock, lockName, ok := lockedGetterLock(list[0])
	if !ok {
		return nil, nil, nil, lockedGetterMode{}, false
	}
	release, releaseName, ok := lockedGetterRelease(list[1])
	if !ok {
		return nil, nil, nil, lockedGetterMode{}, false
	}
	mode, ok := lockedGetterModeOf(lockName, releaseName)
	if !ok {
		return nil, nil, nil, lockedGetterMode{}, false
	}
	closing, ok := list[2].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return nil, nil, nil, lockedGetterMode{}, false
	}
	return lock, release, closing, mode, true
}

// lockedGetterLock requires one expression statement whose one call is a
// zero-argument Lock or RLock with no ellipsis.
func lockedGetterLock(stmt ast.Stmt) (*ast.CallExpr, string, bool) {
	expr, ok := stmt.(*ast.ExprStmt)
	if !ok {
		return nil, "", false
	}
	return lockedGetterCall(expr.X, "Lock", "RLock")
}

// lockedGetterRelease requires one defer statement whose one call is a
// zero-argument Unlock or RUnlock with no ellipsis.
func lockedGetterRelease(stmt ast.Stmt) (*ast.CallExpr, string, bool) {
	deferred, ok := stmt.(*ast.DeferStmt)
	if !ok || deferred.Call == nil {
		return nil, "", false
	}
	return lockedGetterCall(deferred.Call, "Unlock", "RUnlock")
}

// lockedGetterCall requires one call of one of the named methods with no
// arguments and no ellipsis, the forms the model admits.
func lockedGetterCall(expr ast.Expr, names ...string) (*ast.CallExpr, string, bool) {
	call, ok := expr.(*ast.CallExpr)
	if !ok || call.Ellipsis.IsValid() || len(call.Args) != 0 {
		return nil, "", false
	}
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return nil, "", false
	}
	for _, name := range names {
		if selector.Sel.Name == name {
			return call, name, true
		}
	}
	return nil, "", false
}

// lockedGetterMutexField matches one lock call against the checker's own
// direct named field of the receiver — a promoted field, an embedded field and
// a field of another file each miss the index — and requires the field's
// declared type in this file to be exactly the mode's sync member: one
// qualifier bound to the package this file imports unambiguously as sync,
// spelling Mutex for the writer pair and RWMutex for the read pair. An alias
// of the import is the same binding; any other qualifier, member or spelling
// is not the mutex.
func (a *analyzer) lockedGetterMutexField(call *ast.CallExpr, mode lockedGetterMode, receiver *types.Var,
	structure *types.Struct) (*types.Var, bool) {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return nil, false
	}
	mutex, ok := selector.X.(*ast.SelectorExpr)
	if !ok || a.objectOf(mutex.X) != receiver {
		return nil, false
	}
	field, declared, ok := a.directAtomicFieldObject(mutex, structure)
	if !ok {
		return nil, false
	}
	spell, ok := declared.Type.(*ast.SelectorExpr)
	if !ok || spell.Sel.Name != mode.member {
		return nil, false
	}
	qualifier, ok := spell.X.(*ast.Ident)
	if !ok || qualifier == nil {
		return nil, false
	}
	binding, ok := a.evidence.object(qualifier).(*types.PkgName)
	if !ok || binding == nil || binding.Imported() == nil || binding.Imported().Path() != syncPath {
		return nil, false
	}
	if !a.bindsUnambiguousImport(syncPath) {
		return nil, false
	}
	return field, true
}

// lockedGetterResult requires the return to hand back one other bare direct
// field of the same receiver — no conversion, no boxing — whose checked type
// is identical to the one declared result, which must be a valid descriptor
// value.
func (a *analyzer) lockedGetterResult(function *types.Func, closing *ast.ReturnStmt,
	receiver *types.Var, structure *types.Struct) bool {
	returned, ok := closing.Results[0].(*ast.SelectorExpr)
	if !ok || a.objectOf(returned.X) != receiver {
		return false
	}
	field, _, ok := a.directAtomicFieldObject(returned, structure)
	if !ok || field == nil {
		return false
	}
	if !validDescriptorValue(field.Type()) {
		return false
	}
	if !a.evidence.resolved(returned) {
		return false
	}
	declared := function.Signature().Results().At(0).Type()
	return types.Identical(types.Unalias(a.evidence.typeOf(returned)), types.Unalias(declared))
}

// lockedGetterAssumption states what the unloaded import forces on the getter:
// the standard sync signatures of the admitted pair, a valid receiver and
// mutex, and constant work per successful uncontended operation including the
// defer registration. It excludes waiting, contention and scheduling, and
// claims no latency, progress, safety or space guarantee.
func lockedGetterAssumption(mode lockedGetterMode) string {
	return "the import of sync was not loaded, so the model assumes the standard zero-argument " +
		mode.lock + " and " + mode.release + " methods of sync." + mode.member + ", a valid receiver and a valid " +
		"mutex, and fixed Θ(1) work per successful uncontended acquisition, deferred registration, release and " +
		"field copy, excluding waiting, contention and scheduling, and claiming no latency, no progress, no " +
		"safety and no space guarantee"
}

// lockedGetterGuardedAssumption scopes the same lock model to the non-nil path:
// on the nil path the method returns before it acquires anything, so the model
// charges the acquisition, the deferred registration, the release and the field
// copy to the non-nil path alone. The nil test's own shadow assumption qualifies
// the declaration beside it, exactly once, and a boolean guard adds the shadow
// assumption of the one predeclared boolean its early return hands back.
func lockedGetterGuardedAssumption(mode lockedGetterMode) string {
	return "the import of sync was not loaded, so the model assumes the standard zero-argument " +
		mode.lock + " and " + mode.release + " methods of sync." + mode.member + ", a valid receiver and a valid " +
		"mutex, and fixed Θ(1) work per successful uncontended acquisition, deferred registration, release and " +
		"field copy on the non-nil receiver path only, excluding waiting, contention and scheduling, and claiming " +
		"no latency, no progress, no safety and no space guarantee"
}

// lockedGetterBoolShadowAssumption qualifies a use of one predeclared boolean
// the way the nil shadow assumption qualifies nil: a declaration in another
// file of the same package could carry the same name, and this analysis cannot
// read it.
func lockedGetterBoolShadowAssumption(name string) string {
	return "the predeclared " + name + " is not shadowed by a declaration in another file of the " +
		"same package, which this analysis cannot read"
}

// lockedGetterBoolGuardReturnEvidence states the boolean guard's own facts:
// the one predeclared boolean it hands back and the one fixed-size copy it
// performs. Like the nil guard's return, it runs only on the nil path and
// acquires nothing, so it rests on no part of the lock model.
func lockedGetterBoolGuardReturnEvidence(name string) []string {
	return []string{
		"the checker resolved the returned expression to the predeclared " + name,
		"the result is one fixed-size boolean, so the return copies it as a single value",
	}
}

// lockedGetterDeclarationEvidence states the whole declaration's proof: the
// shape, the one mutex field both calls run on, the deferred registration and
// the one fixed-size copy the return performs before that deferred release
// runs. The return statement alone establishes that copy on its own statement;
// the rule claims nothing about the lock calls' and the defer's own
// classifications. The last entry names the result kind the checker resolved:
// a fixed-width scalar and a descriptor are copied the same way, and the proof
// says which one it read rather than claiming the wider of the two. A guarded
// method makes no whole-body three-statement claim: the guard returns early on
// the nil path without acquiring anything, and only the non-nil path is the
// bare three statements. The guard's entry names the one value its return hands
// back — the predeclared nil, or the one predeclared boolean — rather than
// claiming both.
func lockedGetterDeclarationEvidence(caller, mutex string, mode lockedGetterMode, scalar bool,
	guardName string) []string {
	result := "the returned field's checked type is identical to the one declared result, which is one " +
		"fixed-width scalar copied as a single value"
	if !scalar {
		result = "the returned field's checked type is identical to the one declared result, which is a " +
			"valid descriptor value"
	}
	evidence := []string{
		"the declaration of " + caller + " is a non-generic method with one pointer receiver on a local struct " +
			"this file declares, no parameters and one unnamed result",
		"the receiver is a pointer to the local non-generic named struct, resolved by the checker to the method's " +
			"own signature receiver",
	}
	if guardName != "" {
		evidence = append(evidence,
			"the body leads with one guard: an equality test of the receiver itself against the predeclared nil "+
				"that the general nil comparison rule admits, and one statement, a return of the predeclared "+
				guardName+" itself, so the nil path returns early and acquires nothing",
			"after the guard the body is exactly three statements in order: one acquisition, one deferred "+
				"registration and one return, and performs no other work, so only the non-nil path acquires")
	} else {
		evidence = append(evidence,
			"the entire body is exactly three statements in order: one acquisition, one deferred registration and "+
				"one return, and performs no other work")
	}
	return append(evidence,
		"the field "+mutex+" is one direct named field of the receiver at the checker's own field index, "+
			"declared in this file as sync."+mode.member+" behind a qualifier this file imports unambiguously as "+
			syncPath,
		"the acquisition is the zero-argument "+mode.lock+" call and the registration is the deferred "+
			"zero-argument "+mode.release+" call, both on that one mutex field object, so one field is "+
			"acquired once and released once",
		"the return hands back one other direct field of the receiver at the checker's own field index, read "+
			"without conversion or boxing, so the copy is one fixed-size value performed before the deferred "+
			"release runs",
		result)
}

// lockedGetterReturnEvidence states the return statement's own facts: the one
// direct field it reads and the one fixed-size copy it performs. It rests on no
// part of the mutex model, so it names neither the mutex nor the unloaded
// import, and it excludes the deferred release, which the declaration's own
// bound charges.
func lockedGetterReturnEvidence() []string {
	return []string{
		"the returned expression is one direct field of the receiver at the checker's own field index, read " +
			"without conversion or boxing",
		"the statement copies that one field as a fixed-size value and traverses nothing the value refers to",
		"the copy is the only work this statement performs: the acquisition and the deferred release are " +
			"other statements, and the declaration's own bound charges them",
	}
}

const lockedGetterReturnReason = "the return copies one fixed-size field of its receiver and performs no " +
	"other work"

func lockedGetterDeclarationReason(mode lockedGetterMode) string {
	return "the method acquires one direct sync." + mode.member + " field of its receiver, " +
		"defers that mutex's release and returns one other direct field before the deferred release runs, so " +
		"each invocation takes Θ(1) under the conditional locked getter model"
}

// lockedGetterGuardedDeclarationReason states the guarded bound the same way
// the bare reason states its own: the nil path is the early return that
// acquires nothing, and the lock model is charged to the non-nil path alone.
// The reason names the one value the early return hands back — the predeclared
// nil, or the one predeclared boolean — so the nil test and the boolean
// fallback stay distinguished.
func lockedGetterGuardedDeclarationReason(mode lockedGetterMode, guardName string) string {
	return "the method returns the predeclared " + guardName + " without acquiring anything when its receiver " +
		"is nil, and otherwise acquires one direct sync." + mode.member + " field of its receiver, defers that " +
		"mutex's release and returns one other direct field before the deferred release runs, so each invocation " +
		"takes Θ(1) under the conditional guarded locked getter model"
}
