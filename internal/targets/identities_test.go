package targets

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// TestStoredNameWeighsIncompleteEvidence covers the evidence rule for a spelling
// the directory listing does not hold. The listing is seeded as read and empty,
// so the rule is exercised on every file system rather than only where one
// happens to produce the condition: an entry whose own information cannot be
// read — a name too long for the system to stat, for instance — leaves the
// identity scan short of proof, and one match from a short scan is not proof
// either. The queried name is the one on disk, so the scan is reached on a
// case-sensitive file system as well as an aliasing one.
func TestStoredNameWeighsIncompleteEvidence(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "work.go"), []byte("package demo\n"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	given, err := os.Lstat(filepath.Join(dir, "work.go"))
	if err != nil {
		t.Fatalf("lstat: %v", err)
	}
	tests := []struct {
		name string
		// unreadable stands for a directory that could not be read at all.
		unreadable bool
		set        identitySet
		stored     string
		want       nameState
	}{
		{
			name:   "one entry matches",
			set:    identitySet{infos: []fs.FileInfo{given}, complete: true},
			stored: "work.go",
			want:   nameStored,
		},
		{
			name: "several entries share the object",
			set:  identitySet{infos: []fs.FileInfo{given, given}, complete: true},
			want: nameAmbiguous,
		},
		{
			name: "no entry matches",
			set:  identitySet{complete: true},
			want: nameUnsettled,
		},
		{
			name: "the scan did not reach every entry",
			set:  identitySet{infos: []fs.FileInfo{given}},
			want: nameUnsettled,
		},
		{
			name:       "the directory cannot be read",
			unreadable: true,
			set:        identitySet{complete: true},
			want:       nameUnconfirmed,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &selection{
				listings:      map[string]directoryListing{dir: {ok: !tt.unreadable}},
				identityCache: map[string]identitySet{dir: tt.set},
			}
			stored, state := s.storedName(dir, "work.go")
			if state != tt.want {
				t.Errorf("state = %v, want %v", state, tt.want)
			}
			if stored != tt.stored {
				t.Errorf("stored spelling = %q, want %q", stored, tt.stored)
			}
		})
	}
}
