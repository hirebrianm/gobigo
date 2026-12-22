package analysis

import (
	"go/ast"
	"go/types"
)

// A locked setter stores one descriptor parameter into one direct field of its
// receiver after acquiring the receiver's own sync.Mutex or sync.RWMutex field
// and registering that mutex's deferred release. The store copies a fixed-size
// value — a pointer, a string, a slice header, a map handle, a channel or an
// interface — and traverses none of the data behind it, so the body is constant
// whatever the stored value holds. The bound is conditional on the one unloaded
// sync import exactly as the locked getter's is, and only the declaration
// carries it: the assignment keeps its own store-only proof, and the lock calls
// and the defer keep the classifications the general rules already give them.
//
// The rule also covers one callback parameter: an already-created function
// value stored into one direct field of the same signature. The declaration
// then carries the copy assumption beside the lock assumption, and the
// assignment carries the copy assumption alone; nothing runs the callback.
// See functionCopyAssumption.
//
// Only the exclusive Lock and Unlock pair is admitted, over either member; the
// read pair RLock and RUnlock over sync.RWMutex has no setter shape.

// lockedSetterRWMutexExclusive is the exclusive shape over sync.RWMutex: the
// same Lock and Unlock pair as the writer mode, holding the write side of the
// read/write mutex. lockedGetterMutexField's member check admits exactly one
// member for any field declaration, so the two admitted modes never match the
// same field.
var lockedSetterRWMutexExclusive = lockedGetterMode{member: "RWMutex", lock: "Lock", release: "Unlock"}

// composeLockedSetter proves the locked setter shape: a named, non-blank,
// zero-result method with one named parameter on a checked, non-generic local
// pointer receiver whose body is exactly three statements in order — the
// acquisition of one direct sync.Mutex or sync.RWMutex field of the receiver
// through the exclusive pair, the deferred release of that same field, and one
// assignment storing the parameter itself into one other direct field of the
// receiver with an identical type. Every check runs before anything is
// recorded, so a shape this rule refuses leaves each target exactly where the
// other rules left it.
func (a *analyzer) composeLockedSetter(declaration *ast.FuncDecl) (classification, bool) {
	if declaration == nil || declaration.Body == nil || declaration.Name.Name == "_" ||
		declaration.Recv == nil || len(declaration.Recv.List) != 1 ||
		declaration.Type.TypeParams != nil {
		return classification{}, false
	}
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok || function == nil || function.Signature().Results().Len() != 0 {
		return classification{}, false
	}
	param, receiver, structure, ok := a.descriptorSetterBase(declaration, function)
	if !ok {
		return classification{}, false
	}
	// The locked form admits a descriptor or an already-created callback: no
	// fixed-width scalar and no unverified imported spelling.
	callback := false
	switch {
	case validDescriptorType(param.Type()):
	case callbackSignatureOf(param):
		callback = true
	default:
		return classification{}, false
	}
	list := declaration.Body.List
	if len(list) != 3 {
		return classification{}, false
	}
	// The exclusive pair only: the names this proof requires are exactly Lock
	// and Unlock, so a read pair or a mixed pair never reaches the field check.
	// The field may declare either admitted member; the member check admits
	// exactly one of them for any declaration.
	lock, lockName, ok := lockedGetterLock(list[0])
	if !ok || lockName != lockedGetterWriter.lock {
		return classification{}, false
	}
	release, releaseName, ok := lockedGetterRelease(list[1])
	if !ok || releaseName != lockedGetterWriter.release {
		return classification{}, false
	}
	mutex, mode, ok := a.lockedSetterMutex(lock, release, receiver, structure)
	if !ok {
		return classification{}, false
	}
	assign, ok := list[2].(*ast.AssignStmt)
	if !ok || !a.descriptorSetterStore(receiver, structure, param, assign) {
		return classification{}, false
	}
	if a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	a.modeledOperation = true
	// The assignment records its own proof independently of the mutex model:
	// the store alone for a descriptor, and the store under the copy assumption
	// for a callback. The declaration carries the conditional bound under the
	// modeled lock assumption, and under the copy assumption as well when it
	// stores a callback.
	a.recordSetterAssignment(assign, callback)
	// The exclusive Unlock of a read/write mutex can wake many waiting readers
	// at once, so that mode carries the waiting clause the shared wording lacks.
	assumption := lockedGetterAssumption(mode)
	if mode == lockedSetterRWMutexExclusive {
		assumption = lockedSetterRWExclusiveAssumption()
	}
	assumptions := []string{assumption}
	if callback {
		assumptions = append(assumptions, functionCopyAssumption)
	}
	return conditionalConstant(lockedSetterDeclarationEvidence(declaration.Name.Name, mutex.Name(), mode, callback),
		assumptions, lockedSetterDeclarationReason(mode, callback)), true
}

// lockedSetterMutex matches the lock call and the deferred release against the
// receiver's direct fields under one admitted mode: the lock names one direct
// field of the receiver declared as exactly the mode's sync member, and the
// release names that same field object by identity — a second mutex, even one
// declared the same way, is not the field this proof holds. The member check
// admits only one of the two modes for any declaration, so at most one mode
// can match.
func (a *analyzer) lockedSetterMutex(lock, release *ast.CallExpr, receiver *types.Var,
	structure *types.Struct) (*types.Var, lockedGetterMode, bool) {
	for _, mode := range []lockedGetterMode{lockedGetterWriter, lockedSetterRWMutexExclusive} {
		mutex, ok := a.lockedGetterMutexField(lock, mode, receiver, structure)
		if !ok {
			continue
		}
		other, ok := a.lockedGetterMutexField(release, mode, receiver, structure)
		if !ok || other != mutex {
			continue
		}
		return mutex, mode, true
	}
	return nil, lockedGetterMode{}, false
}

// lockedSetterRWExclusiveAssumption states what the unloaded import forces on
// the setter over a sync.RWMutex held exclusively. An exclusive Unlock can
// wake many waiting readers at once, so unlike the shared wording this one
// names the waiting side explicitly: no reader and no writer is waiting
// through the release, and the wakeups an exclusive release performs are
// charged to none of the counted steps.
func lockedSetterRWExclusiveAssumption() string {
	return "the import of sync was not loaded, so the model assumes the standard zero-argument Lock and " +
		"Unlock methods of sync.RWMutex, a valid receiver and a valid mutex, no reader and no writer waiting " +
		"through the release, although an exclusive Unlock can wake many readers at once, and fixed Θ(1) work " +
		"per successful uncontended acquisition, deferred registration, release and field store, excluding " +
		"wakeup, waiting, contention and scheduling, and claiming no latency, no progress, no safety and no " +
		"space guarantee"
}

// lockedSetterDeclarationEvidence states the whole declaration's proof: the
// shape, the one mutex field both calls run on, the deferred registration and
// the one store the assignment performs before that deferred release runs. The
// member named is the mode's own: sync.Mutex or sync.RWMutex. The evidence is
// specific to the store: it claims no copy-out and says nothing about any
// getter, and for a callback it states the copy of the existing value and
// claims no descriptor and no invocation.
func lockedSetterDeclarationEvidence(caller, mutex string, mode lockedGetterMode, callback bool) []string {
	parameter := "descriptor parameter"
	store := "the store copies one fixed-size descriptor and traverses none of the data the stored value refers to, " +
		"performed before the deferred release runs"
	if callback {
		parameter = "callback parameter"
		store = "the store copies the existing function value itself and never invokes it, so the data the value " +
			"captures is not traversed, performed before the deferred release runs"
	}
	return []string{
		"the declaration of " + caller + " is a non-generic method with one pointer receiver on a local struct " +
			"this file declares, one named parameter and no results",
		"the receiver is a pointer to the local non-generic named struct, resolved by the checker to the method's " +
			"own signature receiver",
		"the entire body is exactly three statements in order: one acquisition, one deferred registration and " +
			"one assignment, and performs no other work",
		"the field " + mutex + " is one direct named field of the receiver at the checker's own field index, " +
			"declared in this file as sync." + mode.member + " behind a qualifier this file imports unambiguously as " +
			syncPath,
		"the acquisition is the zero-argument Lock call and the registration is the deferred zero-argument " +
			"Unlock call, both on that one mutex field object, so one field is acquired once and released once",
		"the assignment stores the method's own " + parameter + " into one other direct field of the receiver " +
			"at the checker's own field index, the field and the parameter sharing one type and the store reading " +
			"the parameter itself without conversion or boxing",
		store,
	}
}

func lockedSetterDeclarationReason(mode lockedGetterMode, callback bool) string {
	stored := "one descriptor parameter"
	if callback {
		stored = "one callback parameter"
	}
	return "the method acquires one direct sync." + mode.member + " field of its receiver, defers that mutex's release and " +
		"stores " + stored + " into one other direct field before the deferred release runs, so each " +
		"invocation takes Θ(1) under the conditional locked setter model"
}
