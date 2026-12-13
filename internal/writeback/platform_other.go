//go:build !darwin && !linux

package writeback

import "io/fs"

// supported reports that this platform is not verified.
//
// Every guarantee Replace makes rests on a device-and-inode entry identity and on an
// atomic same-directory rename. Neither can be assumed everywhere Go builds, and an
// assumption that fails is a write over a file the caller never selected, so Replace
// refuses here instead of guessing. The package still compiles on these platforms.
const supported = false

// openFlags are the extra flags every open in this package carries. Unsupported
// platforms never reach an open, so the plain flags keep this file portable.
const openFlags = 0

// linkCount returns one: this platform reports no link count. It is never reached,
// because Replace refuses before it records a result.
func linkCount(fs.FileInfo) uint64 { return 1 }
