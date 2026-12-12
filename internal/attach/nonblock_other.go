//go:build !unix

package attach

// nonblock is nothing where no pipe lies in a folder (Windows).
const nonblock = 0
