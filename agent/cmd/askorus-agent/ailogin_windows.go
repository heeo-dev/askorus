//go:build windows

package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// startInConsole starts exe with args in a new console window: the
// window's own input and output, not the agent's (no handles are passed,
// so the person can answer the sign-in there). The command line is the
// argument array quoted for the program's own parsing; no shell reads it.
func startInConsole(exe string, args []string, dir string) (func(), error) {
	app, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return nil, err
	}
	line, err := windows.UTF16PtrFromString(consoleLine(exe, args))
	if err != nil {
		return nil, err
	}
	wd, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return nil, err
	}
	si := windows.StartupInfo{Cb: uint32(unsafe.Sizeof(windows.StartupInfo{}))}
	var pi windows.ProcessInformation
	if err := windows.CreateProcess(app, line, nil, nil, false, windows.CREATE_NEW_CONSOLE|windows.CREATE_UNICODE_ENVIRONMENT, nil, wd, &si, &pi); err != nil {
		return nil, err
	}
	windows.CloseHandle(pi.Thread)
	return func() {
		windows.WaitForSingleObject(pi.Process, windows.INFINITE)
		windows.CloseHandle(pi.Process)
	}, nil
}

// consoleLine is exe and args as one command line, each quoted as the
// Windows C runtime reads it back.
func consoleLine(exe string, args []string) string {
	return windows.ComposeCommandLine(append([]string{exe}, args...))
}
