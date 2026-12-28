//go:build windows

package cmd

import "os"

// openReadNoBlock opens for reading. Windows has no FIFOs that block an open.
const openReadNoBlock = os.O_RDONLY
