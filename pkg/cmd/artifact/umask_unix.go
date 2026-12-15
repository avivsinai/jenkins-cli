//go:build unix

package artifact

import (
	"os"
	"syscall"
)

func currentUmask() os.FileMode {
	mask := syscall.Umask(0)
	syscall.Umask(mask)
	return os.FileMode(mask)
}
