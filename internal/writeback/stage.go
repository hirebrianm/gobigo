package writeback

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
)

// staged is a prepared candidate: the temporary file in the target's directory
// that holds the final bytes, together with the entry it was created as.
//
// The name is what publication renames, and the entry is what confirms the name
// still denotes the file this call prepared. Comparing both is what keeps the rename
// from publishing something another process substituted for it.
type staged struct {
	// name is the temporary file's name within the target's directory.
	name string
	// entry is the created file as its own descriptor reported it, captured before
	// any hook ran and after nothing had a chance to substitute the name.
	entry fs.FileInfo
	// pin holds a read descriptor on the same file, kept open after the writing
	// descriptor is closed and until every operation that relies on the entry's
	// identity has finished — the publication checks included, and the conditional
	// cleanup that runs when they refuse.
	//
	// The record in entry alone cannot do this job. Once the writing descriptor is
	// closed and the name unlinked, the inode can be handed straight to a new file
	// at that name, so the device and inode pair in entry would then match a file
	// this call never created and the cleanup would remove it. Holding a descriptor
	// keeps the original inode allocated, which is what makes the comparison sound.
	pin *os.File
}

// release closes the descriptor held on the staged candidate.
//
// Closing is idempotent, so a path that both fails and cleans up cannot close the
// descriptor twice.
func (s *staged) release() {
	if s.pin != nil {
		_ = s.pin.Close()
		s.pin = nil
	}
}

// stage writes the candidate to a private temporary file in the target's own
// directory.
//
// The file is created exclusively with private permission bits, so a name
// collision is a refusal rather than an overwrite of a file this call does not
// own. The bits the published file must carry are applied to it before the
// rename. The candidate is the only thing written — no stripped intermediate ever
// reaches the disk, which is what specification test REF-5 requires.
//
// Every step that can fail does so here, before publication: the write itself, the
// permission bits the published file must carry, the flush to stable storage, and
// the close. A file that could not be prepared completely is never returned, and
// therefore never published.
//
// No failure leaves a descriptor open, and the order the cleanup runs in is what
// makes both halves of that true. The entry this call owns is discarded first,
// while the writer — or the read pin, once the writer is closed — still holds the
// inode, so the comparison it makes cannot be fooled by a reused inode. Only then
// are the descriptors closed.
func stage(t *target, candidate []byte, hook func(stage, path string) error) (staged, error) {
	name := uniqueName()

	file, err := t.dir.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY|openFlags, 0o600)
	if err != nil {
		return staged{}, fmt.Errorf("gobigo: cannot create a temporary file in the directory of %s: %w", t.path, err)
	}
	// The entry is recorded from the descriptor, at the only moment its name is
	// known to denote what was just created. The pathname cannot be used instead:
	// after Close it may name another entry, and recording it then would let a
	// substitution be adopted as this call's own file.
	entry, err := file.Stat()
	if err != nil {
		// The descriptor is closed before the failure is returned. The name is
		// not removed: without the entry there is nothing to verify the pathname
		// against, and unlinking an unverified pathname could destroy an entry
		// another process placed there.
		_ = file.Close()
		return staged{}, fmt.Errorf("gobigo: cannot examine the candidate staged for %s: %w", t.path, err)
	}
	prepared := staged{name: name, entry: entry}

	// From here the temporary file is owned by this call, so a failure anywhere
	// must close the descriptors held on it and must not leave the file behind.
	//
	// The conditional discard runs first, while the writer — or, once the writer
	// is closed, the verified read pin — still holds the inode. That is what makes
	// its os.SameFile comparison sound: an inode freed by a close can be handed to a
	// new file at the same name before the entry is examined, so comparing the entry
	// after the descriptors are gone could mistake a replacement for this call's own
	// file. The writer is then closed if it is still open, and the pin released.
	cleanup := true
	writerClosed := false
	defer func() {
		if cleanup {
			t.discard(prepared)
			if !writerClosed {
				_ = file.Close()
			}
			prepared.release()
		}
	}()

	// A read descriptor on the same file is taken while the writing one is still
	// open, so there is no moment at which the file exists but no descriptor does.
	// The writer is closed further down, before publication; from then on this
	// descriptor is the only thing keeping the file's inode — and therefore its
	// identity — alive.
	pin, err := t.dir.OpenFile(name, os.O_RDONLY|openFlags, 0)
	if err != nil {
		return staged{}, fmt.Errorf("gobigo: cannot hold the candidate staged for %s open: %w", t.path, err)
	}
	prepared.pin = pin
	held, err := pin.Stat()
	if err != nil {
		return staged{}, fmt.Errorf("gobigo: cannot examine the candidate staged for %s: %w", t.path, err)
	}
	if !os.SameFile(held, entry) {
		// The writer holds the file this call created, so its inode cannot have been
		// reused: the name now denotes a different file, substituted in the interval
		// between creating it and holding it open. Nothing is written through it,
		// and the name is left alone because it no longer denotes the file this call
		// owns.
		return staged{}, fmt.Errorf("gobigo: the candidate staged for %s was substituted before it could be written; "+
			"the write is refused rather than publishing a file this call never prepared", t.path)
	}

	// Each step reports through the observation hook before it runs, so a test can
	// place a failure or a change at an exact point after the previous step
	// completed and before the next one acts. On the shipped path the hook is nil
	// and these are no-ops.
	if err := observe(hook, "write", t.path); err != nil {
		return staged{}, fmt.Errorf("gobigo: cannot write the candidate staged for %s: %w", t.path, err)
	}
	if _, err := file.Write(candidate); err != nil {
		return staged{}, fmt.Errorf("gobigo: cannot write the candidate staged for %s: %w", t.path, err)
	}
	// The temporary file is created privately. The published file must carry the
	// target's permission bits instead, and they are set before the rename so the
	// target never exists with the wrong mode.
	if err := observe(hook, "chmod", t.path); err != nil {
		return staged{}, fmt.Errorf("gobigo: cannot apply the permission bits of %s to the staged candidate: %w", t.path, err)
	}
	if err := file.Chmod(t.perm); err != nil {
		return staged{}, fmt.Errorf("gobigo: cannot apply the permission bits of %s to the staged candidate: %w", t.path, err)
	}
	if err := observe(hook, "sync", t.path); err != nil {
		return staged{}, fmt.Errorf("gobigo: cannot flush the candidate staged for %s: %w", t.path, err)
	}
	if err := file.Sync(); err != nil {
		return staged{}, fmt.Errorf("gobigo: cannot flush the candidate staged for %s: %w", t.path, err)
	}
	if err := observe(hook, "close", t.path); err != nil {
		return staged{}, fmt.Errorf("gobigo: cannot close the candidate staged for %s: %w", t.path, err)
	}
	// The successful path closes explicitly and reports a close failure. A close
	// failure is reported, and the cleanup still removes the entry this call owns —
	// but it does not close the writer a second time.
	writerClosed = true
	if err := file.Close(); err != nil {
		return staged{}, fmt.Errorf("gobigo: cannot close the candidate staged for %s: %w", t.path, err)
	}
	cleanup = false
	return prepared, nil
}

// discard removes a staged candidate this call still owns.
//
// The name is removed only while the entry it denotes is the one this call created.
// A name this call no longer owns may hold an entry another process placed there,
// and deleting that would destroy a file this call never made.
func (t *target) discard(prepared staged) {
	info, err := t.dir.Lstat(prepared.name)
	if err != nil || !os.SameFile(info, prepared.entry) {
		return
	}
	_ = t.dir.Remove(prepared.name)
}

// observe reports what the operation hook has to say about a point, if any.
//
// The hook is nil on the shipped path, so this is a nil check and nothing else. Its
// only purpose is to let a test place a failure or a change at an exact point inside
// one call, which is how the cleanup and conflict guarantees are tested
// deterministically rather than by racing them.
func observe(hook func(stage, path string) error, stage, path string) error {
	if hook == nil {
		return nil
	}
	return hook(stage, path)
}

// uniqueName returns a short temporary name for a staged candidate.
//
// The prefix keeps a staged file identifiable to whoever lists the directory, and
// the suffix is drawn from crypto/rand. No claim is made that collisions do not
// occur: the name is created exclusively, so any collision is a refusal rather
// than a reason to write over a file this call does not own.
func uniqueName() string {
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		// crypto/rand does not fail on a supported platform. Should it, the zero
		// suffix still yields an exclusively created name, and a collision is
		// refused rather than overwritten.
		suffix = [8]byte{}
	}
	return ".gobigo-writeback-" + hex.EncodeToString(suffix[:])
}
