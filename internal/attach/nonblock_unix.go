//go:build unix

package attach

import "syscall"

// nonblock has the opening of a pipe return at once, with or without
// somebody at its other end. Without it an open for reading waits for a
// writer, for as long as none comes.
const nonblock = syscall.O_NONBLOCK
