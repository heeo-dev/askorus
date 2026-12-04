package update

import (
	"errors"
	"syscall"

	"golang.org/x/sys/windows"
)

// diskFree is the room a program may still use on the drive of dir.
func diskFree(dir string) (int64, bool) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, false
	}
	var free uint64
	if windows.GetDiskFreeSpaceEx(p, &free, nil, nil) != nil {
		return 0, false
	}
	return int64(min(free, 1<<62)), true
}

// isDiskFull reports whether err says the drive is full.
func isDiskFull(err error) bool {
	var e syscall.Errno
	return errors.As(err, &e) && (e == windows.ERROR_DISK_FULL || e == windows.ERROR_HANDLE_DISK_FULL)
}
