//go:build darwin || linux

package writeback

import (
	"io/fs"
	"syscall"
)

// supported reports whether this platform provides the semantics the guarantees
// rely on: a device-and-inode identity for every entry, and an atomic
// same-directory rename.
const supported = true

// openFlags are the extra flags every open in this package carries.
//
// O_NOFOLLOW makes an open refuse a symbolic link substituted for the entry instead
// of following it, and O_NONBLOCK makes it return an error rather than wait when the
// entry has become a FIFO. Both only matter for entries this package has already
// examined, and both keep a swap underfoot from turning a refusal into a hang or a
// write through a link.
const openFlags = syscall.O_NOFOLLOW | syscall.O_NONBLOCK

// linkCount returns how many directory names reach the entry info describes.
func linkCount(info fs.FileInfo) uint64 {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		return uint64(stat.Nlink)
	}
	return 1
}
