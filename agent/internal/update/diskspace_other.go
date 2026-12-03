//go:build !windows && !linux && !darwin

package update

import (
	"errors"
	"syscall"
)

// diskFree is not looked at here: the download finds a full disk itself.
func diskFree(string) (int64, bool) { return 0, false }

// isDiskFull reports whether err says the file system is full.
func isDiskFull(err error) bool {
	var e syscall.Errno
	return errors.As(err, &e) && e == syscall.ENOSPC
}
