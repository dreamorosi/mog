//go:build !windows

package cmd

import (
	"os"
	"syscall"
)

// openReadNoBlock opens for reading without waiting for a writer, as opening
// a FIFO otherwise would. Reads from a regular file are unaffected.
const openReadNoBlock = os.O_RDONLY | syscall.O_NONBLOCK
