//go:build linux || darwin

package explorer

import (
	"io/fs"
	"os"
	"strings"
	"syscall"
)

const readFlags = os.O_RDONLY | syscall.O_NONBLOCK

func hidden(e fs.DirEntry) bool { return strings.HasPrefix(e.Name(), ".") }
