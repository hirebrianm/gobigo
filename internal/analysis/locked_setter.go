package analysis

import (
	"go/ast"
	"go/types"
)

// A locked setter stores one descriptor parameter into one direct field of its
// receiver after acquiring the receiver's own sync.Mutex field and registering
// that mutex's deferred release. The store copies a fixed-size value — a
// pointer, a string, a slice header, a map handle, a channel or an interface —
// and traverses none of the data behind it, so the body is constant whatever
// the stored value holds. The bound is conditional on the one unloaded sync
// import exactly as the locked getter's is, and only the declaration carries
// it: the assignment keeps its own store-only proof, and the lock calls and
// the defer keep the classifications the general rules already give them.
//
// Only the writer pair is admitted; the read pair over sync.RWMutex has no
// setter shape yet.

// composeLockedSetter proves the locked setter shape: a named, non-blank,
// zero-result method with one named parameter on a checked, non-generic local
// pointer receiver whose body is exactly three statements in order — the
// acquisition of one direct sync.Mutex field of the receiver, the deferred
// release of that same field, and one assignment storing the parameter itself
// into one other direct field of the receiver with an identical type. Every
// check runs before anything is recorded, so a shape this rule refuses leaves
// each target exactly where the other rules left it.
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
	// The locked form admits the descriptor parameter alone: no callback, no
	// fixed-width scalar and no unverified imported spelling.
	if !validDescriptorType(param.Type()) {
		return classification{}, false
	}
	list := declaration.Body.List
	if len(list) != 3 {
		return classification{}, false
	}
	// The writer pair only: the names this proof requires are exactly Lock and
	// Unlock, so a mixed pair never reaches the field check.
	lock, lockName, ok := lockedGetterLock(list[0])
	if !ok || lockName != lockedGetterWriter.lock {
		return classification{}, false
	}
	release, releaseName, ok := lockedGetterRelease(list[1])
	if !ok || releaseName != lockedGetterWriter.release {
		return classification{}, false
	}
	mutex, ok := a.lockedGetterMutexField(lock, lockedGetterWriter, receiver, structure)
	if !ok {
		return classification{}, false
	}
	// The release must run on the same mutex field by object identity: a second
	// mutex, even one declared the same way, is not the field this proof holds.
	other, ok := a.lockedGetterMutexField(release, lockedGetterWriter, receiver, structure)
	if !ok || other != mutex {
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
	// The assignment's own proof rests on the store alone, so it records
	// independently of the mutex model; the declaration carries the conditional
	// bound under the one modeled assumption.
	a.recordSetterAssignment(assign, false)
	return conditionalConstant(lockedSetterDeclarationEvidence(declaration.Name.Name, mutex.Name()),
		[]string{lockedGetterAssumption(lockedGetterWriter)}, lockedSetterDeclarationReason()), true
}

// lockedSetterDeclarationEvidence states the whole declaration's proof: the
// shape, the one mutex field both calls run on, the deferred registration and
// the one fixed-size store the assignment performs before that deferred release
// runs. The evidence is specific to the store: it claims no copy-out and says
// nothing about any getter.
func lockedSetterDeclarationEvidence(caller, mutex string) []string {
	return []string{
		"the declaration of " + caller + " is a non-generic method with one pointer receiver on a local struct " +
			"this file declares, one named parameter and no results",
		"the receiver is a pointer to the local non-generic named struct, resolved by the checker to the method's " +
			"own signature receiver",
		"the entire body is exactly three statements in order: one acquisition, one deferred registration and " +
			"one assignment, and performs no other work",
		"the field " + mutex + " is one direct named field of the receiver at the checker's own field index, " +
			"declared in this file as sync.Mutex behind a qualifier this file imports unambiguously as " +
			syncPath,
		"the acquisition is the zero-argument Lock call and the registration is the deferred zero-argument " +
			"Unlock call, both on that one mutex field object, so one field is acquired once and released once",
		"the assignment stores the method's own descriptor parameter into one other direct field of the receiver " +
			"at the checker's own field index, the field and the parameter sharing one type and the store reading " +
			"the parameter itself without conversion or boxing",
		"the store copies one fixed-size descriptor and traverses none of the data the stored value refers to, " +
			"performed before the deferred release runs",
	}
}

func lockedSetterDeclarationReason() string {
	return "the method acquires one direct sync.Mutex field of its receiver, defers that mutex's release and " +
		"stores one descriptor parameter into one other direct field before the deferred release runs, so each " +
		"invocation takes Θ(1) under the conditional locked setter model"
}
