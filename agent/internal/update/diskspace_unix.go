//go:build linux || darwin

package update

import (
	"errors"
	"syscall"

	"golang.org/x/sys/unix"
)

// diskFree is the room a program may still use on the file system of dir.
func diskFree(dir string) (int64, bool) {
	var st unix.Statfs_t
	if unix.Statfs(dir, &st) != nil {
		return 0, false
	}
	return int64(min(uint64(st.Bavail)*uint64(st.Bsize), 1<<62)), true
}

// isDiskFull reports whether err says the file system is full.
func isDiskFull(err error) bool {
	var e syscall.Errno
	return errors.As(err, &e) && (e == syscall.ENOSPC || e == syscall.EDQUOT)
}
