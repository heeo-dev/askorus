//go:build windows

package early

import (
	"os"
	"syscall"
	"unsafe"
)

var kernel32 = syscall.NewLazyDLL("kernel32.dll")

// kind is the kind of a standard handle.
func kind(h syscall.Handle) string {
	if h == 0 || h == syscall.InvalidHandle {
		return KindNone
	}
	var mode uint32
	if syscall.GetConsoleMode(h, &mode) == nil {
		return KindConsole
	}
	switch t, err := syscall.GetFileType(h); {
	case err != nil:
		return KindOther
	case t == syscall.FILE_TYPE_PIPE:
		return KindPipe
	case t == syscall.FILE_TYPE_DISK:
		return KindFile
	}
	return KindOther
}

// facts reads how this process was started.
func facts() Facts {
	f := Facts{Args: os.Args[1:]}
	var ids [4]uint32
	if n, _, _ := kernel32.NewProc("GetConsoleProcessList").Call(uintptr(unsafe.Pointer(&ids[0])), uintptr(len(ids))); n > 0 {
		f.Console = int(n)
	}
	w, _, _ := kernel32.NewProc("GetConsoleWindow").Call()
	f.Window = w != 0
	in, _ := syscall.GetStdHandle(syscall.STD_INPUT_HANDLE)
	out, _ := syscall.GetStdHandle(syscall.STD_OUTPUT_HANDLE)
	errOut, _ := syscall.GetStdHandle(syscall.STD_ERROR_HANDLE)
	f.In, f.Out, f.Err = kind(in), kind(out), kind(errOut)
	var si syscall.StartupInfo
	if syscall.GetStartupInfo(&si) == nil && si.Flags&syscall.STARTF_USESHOWWINDOW != 0 {
		const swShowMinimized, swMinimize, swShowMinNoActive = 2, 6, 7
		switch si.ShowWindow {
		case swShowMinimized, swMinimize, swShowMinNoActive:
			f.Minimized = true
		}
	}
	return f
}

func init() {
	Launch = FromEnv(os.Getenv(LaunchEnv))
	os.Unsetenv(LaunchEnv)
	if Launch != "" {
		return // the relaunched program: it has no console window
	}
	how := Relaunch(facts())
	if how == "" {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	line := `"` + exe + `"`
	if len(os.Args) > 1 {
		line += " start" // the only argument Relaunch takes
	}
	app, err1 := syscall.UTF16PtrFromString(exe)
	cmd, err2 := syscall.UTF16PtrFromString(line)
	if err1 != nil || err2 != nil {
		return
	}
	os.Setenv(LaunchEnv, how)
	defer os.Unsetenv(LaunchEnv)
	const createNoWindow = 0x08000000
	si := syscall.StartupInfo{Cb: uint32(unsafe.Sizeof(syscall.StartupInfo{}))}
	var pi syscall.ProcessInformation
	if syscall.CreateProcess(app, cmd, nil, nil, false, createNoWindow, nil, nil, &si, &pi) != nil {
		return // goes on in this window, as before #59
	}
	syscall.CloseHandle(pi.Thread)
	syscall.CloseHandle(pi.Process)
	os.Exit(0)
}
